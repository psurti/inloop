// Package lsp asks language servers where names are defined and used. A server
// is a program that the user has installed, one for each language.
package lsp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Server describes how to run the server of a language.
type Server struct {
	Name     string // for the user
	language string
	install  string
	programs []program         // the first one that is installed is used
	files    map[string]string // file extension -> the protocol's name for the language
	settings map[string]any    // by section
	options  any               // sent at the start
	// Some answer before they know the project, and then leave places out. loaded
	// recognises the notice that ends this. patience is how long zm waits for
	// a notice that is not promised, or 0 for as long as it takes.
	loaded   func(method string, params []byte) bool
	patience time.Duration
}

type program struct {
	name string
	args []string
	zed  string // the folder in which Zed installs it
}

// A server reads code that may come from somebody else, so these settings turn
// off what would run or fetch more programs.
var rust = map[string]any{
	"cargo":       map[string]any{"buildScripts": map[string]any{"enable": false}},
	"procMacro":   map[string]any{"enable": false},
	"checkOnSave": false,
}

var stdio = []string{"--stdio"}

var servers = []*Server{
	{
		Name: "gopls", language: "Go", install: "go install golang.org/x/tools/gopls@latest",
		programs: []program{{name: "gopls"}},
		files:    map[string]string{".go": "go"},
	},
	{
		Name: "vtsls", language: "TypeScript and JavaScript", install: "npm install -g @vtsls/language-server",
		programs: []program{{"vtsls", stdio, "vtsls"}, {"typescript-language-server", stdio, "typescript-language-server"}},
		files: map[string]string{".ts": "typescript", ".mts": "typescript", ".cts": "typescript", ".tsx": "typescriptreact",
			".js": "javascript", ".mjs": "javascript", ".cjs": "javascript", ".jsx": "javascriptreact"},
		settings: map[string]any{"typescript": map[string]any{"disableAutomaticTypeAcquisition": true}},
	},
	{
		Name: "basedpyright", language: "Python", install: "npm install -g basedpyright",
		programs: []program{{"basedpyright-langserver", stdio, "basedpyright"}, {"pyright-langserver", stdio, "pyright"}},
		files:    map[string]string{".py": "python", ".pyi": "python"},
		loaded: func(method string, params []byte) bool { // "Found 2 source files", or "No source files found."
			return method == "window/logMessage" && bytes.Contains(params, []byte("source file"))
		},
		patience: 10 * time.Second,
	},
	{
		Name: "rust-analyzer", language: "Rust", install: "rustup component add rust-analyzer",
		programs: []program{{name: "rust-analyzer"}},
		files:    map[string]string{".rs": "rust"},
		settings: map[string]any{"rust-analyzer": rust}, options: rust,
		loaded: func(method string, params []byte) bool {
			var s struct{ Quiescent bool }
			return method == "experimental/serverStatus" && json.Unmarshal(params, &s) == nil && s.Quiescent
		},
	},
}

// For gives the server for a file.
func For(path string) (*Server, error) {
	ext := strings.ToLower(filepath.Ext(path))
	for _, s := range servers {
		if s.files[ext] != "" {
			return s, nil
		}
	}
	if ext == "" {
		ext = "these"
	}
	return nil, fmt.Errorf("zm has no code navigation for %s files, only for Go, TypeScript, JavaScript, Python and Rust", ext)
}

// find gives the command that starts the server.
func (s *Server) find() ([]string, error) {
	for _, p := range s.programs {
		if f, err := exec.LookPath(p.name); err == nil {
			return append([]string{f}, p.args...), nil
		}
	}
	if d, err := os.UserConfigDir(); err == nil {
		for _, p := range s.programs {
			f, err := exec.LookPath(filepath.Join(d, "Zed", "languages", p.zed, "node_modules", ".bin", p.name))
			if p.zed != "" && err == nil {
				return append([]string{f}, p.args...), nil
			}
		}
	}
	return nil, fmt.Errorf("%s needs %s, which was not found. To install it: %s", s.language, s.Name, s.install)
}
