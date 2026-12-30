// Package agentdesk has the texts and the page that come with agent-desk.
package agentdesk

import "embed"

// Texts has the guide, in guide/, and the skill for writing, in skills/.
//
//go:embed guide skills
var Texts embed.FS

// Page has the page of the board, in web/, with its worker, its pictures and its fonts.
//
//go:embed web/board.html web/board.css web/board.js web/board-repos.js web/board-design.js web/sw.js web/fonts web/icons web/images web/mascot
var Page embed.FS
