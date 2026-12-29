package page

import (
	"errors"
	"html"
	"io"
	"os"
	"regexp"
	"strings"

	mmaid "github.com/aaronsb/mmaid-go"
	mermaid "github.com/zkrebbekx/go-mermaid"
)

const (
	incomplete = "This diagram could not be drawn completely"
	tooWide    = "The window is too narrow for the drawing of this diagram"
)

var (
	labels = regexp.MustCompile(`(?s)<text[^>]*>(.*?)</text>`)
	tags   = regexp.MustCompile(`<[^>]*>`)
	entity = regexp.MustCompile(`#(\w+);`) // Mermaid writes &quot; as #quot;
	// go-mermaid shows this setting of a subgraph as if it were a label.
	direction = regexp.MustCompile(`(?m)^[ \t]*direction[ \t]+(?:TB|TD|BT|LR|RL)[ \t]*;?[ \t]*$`)
	newline   = regexp.MustCompile(`(?i)<br[ \t]*/?>`)
	sideways  = regexp.MustCompile(`(?m)^([ \t]*(?:flowchart|graph)[ \t]+)(?:LR|RL)\b`)
)

// drawDiagram checks a diagram with one package and draws it with another. It
// runs in a hidden copy. A warning from the second counts as a failure.
func drawDiagram(src string, w int) *Drawing {
	svg, err := mermaid.Render(src)
	if errors.Is(err, mermaid.ErrUnsupported) {
		return &Drawing{Reason: "inloop cannot draw this type of diagram: " + kindOf(src)}
	}
	if err != nil {
		return &Drawing{Reason: "This diagram has a mistake: " + reason(err)}
	}
	var words []string
	said := direction.ReplaceAllString(html.UnescapeString(entity.ReplaceAllString(src, "&$1;")), "")
	for _, m := range labels.FindAllSubmatch(svg, -1) {
		for _, x := range strings.Fields(html.UnescapeString(tags.ReplaceAllString(string(m[1]), " "))) {
			if strings.Contains(said, x) { // the package adds words of its own
				words = append(words, x)
			}
		}
	}
	if strings.HasPrefix(kindOf(src), "sequenceDiagram") { // the drawing would show the tag
		src = newline.ReplaceAllString(src, " ")
	}
	g := drawText(src, words, w)
	if g.Reason == tooWide && sideways.MatchString(src) {
		at := sideways.FindStringSubmatchIndex(src)
		if t := drawText(src[:at[3]]+"TD"+src[at[1]:], words, w); t.Reason == "" {
			t.Turned = true
			return t
		}
	}
	return g
}

func drawText(src string, words []string, w int) *Drawing {
	s, warned := quietly(func() string { return mmaid.Render(src) })
	if warned || strings.TrimSpace(s) == "" || strings.Contains(s, "[mmaid] internal error") {
		return &Drawing{Reason: incomplete}
	}
	for _, x := range words {
		if !strings.Contains(s, x) {
			return &Drawing{Reason: incomplete}
		}
	}
	g := &Drawing{}
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimRight(l, " ")
		if l == "" && len(g.Lines) == 0 {
			continue
		}
		if width(l) > w {
			return &Drawing{Reason: tooWide}
		}
		g.Lines = append(g.Lines, l)
	}
	for len(g.Lines) > 0 && g.Lines[len(g.Lines)-1] == "" {
		g.Lines = g.Lines[:len(g.Lines)-1]
	}
	return g
}

// quietly runs fn and notes whether it wrote to standard error. Only a hidden
// copy may do this, because it changes the whole process.
func quietly(fn func() string) (string, bool) {
	r, w, err := os.Pipe()
	if err != nil {
		return fn(), false
	}
	said := make(chan int64)
	go func() {
		n, _ := io.Copy(io.Discard, r)
		said <- n
	}()
	was := os.Stderr
	os.Stderr = w
	s := fn()
	os.Stderr = was
	w.Close()
	n := <-said
	r.Close()
	return s, n > 0
}

// kindOf gives the word that names a diagram's type.
func kindOf(src string) string {
	inside := false
	for _, l := range strings.Split(src, "\n") {
		l = strings.TrimSpace(l)
		if l == "---" {
			inside = !inside
			continue
		}
		if l == "" || inside || strings.HasPrefix(l, "%%") {
			continue
		}
		f := []rune(strings.Fields(l)[0])
		return string(f[:min(len(f), 40)])
	}
	return "it has no type"
}

var place = regexp.MustCompile(`(?i)\b(at |on )?line \d+:?,? ?|\bcol(umn)? \d+:?,? ?|\b\d+:\d+:? ?`)

// reason shortens an error. Its line number is left out, because it is wrong
// when settings or style lines come before the mistake.
func reason(err error) string {
	s := strings.ReplaceAll(err.Error(), "\n", " ")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "mermaid: "), "parse error: ")
	return strings.TrimSpace(place.ReplaceAllString(s, ""))
}
