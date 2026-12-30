package github

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"time"

	"agent-desk/internal/host"
	"agent-desk/internal/text"
)

const (
	photoHost = "avatars.githubusercontent.com"
	maxPhoto  = 500_000 // bytes
	photoTime = 10 * time.Second
)

var aLogin = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// PhotoKind is the type of a photo that can be shown, by what it holds and not by what it says it is. "": it is none.
func PhotoKind(photo []byte) string {
	if kind := http.DetectContentType(photo); len(photo) <= maxPhoto && (kind == "image/png" || kind == "image/jpeg") {
		return kind
	}
	return ""
}

// Photo asks GitHub for the photo of somebody. Its address is only followed to where GitHub has the photos.
func Photo(run host.Run, get http.RoundTripper, login string) ([]byte, error) {
	if !aLogin.MatchString(login) { // as that of a bot
		return nil, errors.New("not a login")
	}
	r, err := run(host.Command{Name: "gh", Args: []string{"api", "users/" + login, "--jq", ".avatar_url"}, Timeout: photoTime})
	if err != nil {
		return nil, err
	}
	at, err := url.Parse(text.Trim(r.Stdout))
	if err != nil || r.Code != 0 || at.Scheme != "https" || at.Host != photoHost {
		return nil, errors.New("GitHub gives no address of it")
	}
	query := at.Query()
	query.Set("s", "96") // pixels
	at.RawQuery = query.Encode()
	ctx, stop := context.WithTimeout(context.Background(), photoTime)
	defer stop()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, err
	}
	res, err := get.RoundTrip(request) // and it goes nowhere else
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	photo, err := io.ReadAll(io.LimitReader(res.Body, maxPhoto+1))
	if err != nil {
		return nil, err
	} else if res.StatusCode != http.StatusOK || PhotoKind(photo) == "" {
		return nil, fmt.Errorf("what comes is no photo (%d)", res.StatusCode)
	}
	return photo, nil
}
