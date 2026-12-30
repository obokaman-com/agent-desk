package work

import (
	"bufio"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"agent-desk/internal/journal"
	"agent-desk/internal/text"
)

// The diff of a pull request is read from the file where git left it, a line at a time: it can be very big, and so can one of its lines.

var aHunk = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// eachLine gives each line of the hunks of the text files of a patch, with its number after the change, or before it for a removed one, and with
// its text as the bytes of the file. first: it is the first one of its hunk. The counts of the header say when a hunk ends, so a line of content
// that looks like a header is only content.
func eachLine(patch string, each func(path string, l journal.CodeLine, first bool)) error {
	file, err := os.Open(patch)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	var path string
	var first bool
	var was, at, oldLeft, newLeft int
	take := func(line string) {
		if oldLeft > 0 || newLeft > 0 {
			sign, content := " ", ""
			if line != "" {
				sign, content = line[:1], line[1:]
			}
			n := at
			switch sign {
			case "+":
				at, newLeft = at+1, newLeft-1
			case "-":
				n, was, oldLeft = was, was+1, oldLeft-1
			case " ":
				at, was, oldLeft, newLeft = at+1, was+1, oldLeft-1, newLeft-1
			default:
				return
			}
			each(path, journal.CodeLine{N: n, Sign: sign, Text: content}, first)
			first = false
		} else if name, ok := strings.CutPrefix(line, "+++ "); ok { // of a file that is deleted it says /dev/null, and all its lines are removed ones
			path = strings.TrimPrefix(unquote(text.Valid(strings.TrimSuffix(name, "\t"))), "b/")
		} else if h := aHunk.FindStringSubmatch(line); h != nil {
			number := func(s string) int {
				if s == "" {
					return 1
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			was, oldLeft, at, newLeft, first = number(h[1]), number(h[2]), number(h[3]), number(h[4]), true
		}
	}
	for r := bufio.NewReader(file); ; {
		line, err := r.ReadString('\n')
		if err == io.EOF {
			if line != "" {
				take(line)
			}
			return nil
		}
		if err != nil {
			return err
		}
		take(strings.TrimSuffix(line, "\n"))
	}
}

var escapes = map[byte]byte{'t': '\t', 'n': '\n', 'a': '\a', 'b': '\b', 'f': '\f', 'r': '\r', 'v': '\v'}

// git writes a path with odd characters between quotes, in C style with octal bytes.
func unquote(s string) string {
	if !strings.HasPrefix(s, `"`) || !strings.HasSuffix(s, `"`) {
		return s
	}
	body := s[1:max(1, len(s)-1)]
	var out []byte
	for i := 0; i < len(body); {
		r, size := utf8.DecodeRuneInString(body[i:])
		switch {
		case r == '\\' && i+1 < len(body) && body[i+1] >= '0' && body[i+1] <= '7':
			n, _ := strconv.ParseUint(body[i+1:min(i+4, len(body))], 8, 16)
			out, size = append(out, byte(n)), 4
		case r == '\\' && i+1 < len(body):
			c, known := escapes[body[i+1]]
			if !known {
				c = body[i+1]
			}
			out, size = append(out, c), 2
		default:
			out = utf8.AppendRune(out, r)
		}
		i += size
	}
	return text.Valid(string(out))
}

func readLines(patch string) (map[string]map[int]bool, error) {
	lines := map[string]map[int]bool{}
	err := eachLine(patch, func(path string, l journal.CodeLine, _ bool) {
		if l.Sign == "-" {
			return
		}
		if lines[path] == nil {
			lines[path] = map[int]bool{}
		}
		lines[path][l.N] = true
	})
	return lines, err
}
