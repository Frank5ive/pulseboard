package md

import (
	"strings"
	"testing"
)

func TestRenderBasics(t *testing.T) {
	cases := map[string]string{
		"**bold** and *it* and ~~gone~~ and `x<y`": "<p><strong>bold</strong> and <em>it</em> and <del>gone</del> and <code>x&lt;y</code></p>",
		"## Title":                          "<h4>Title</h4>",
		"# Top":                             "<h3>Top</h3>",
		"- a\n- b":                          "<ul><li>a</li><li>b</li></ul>",
		"1. a\n2. b":                        "<ol><li>a</li><li>b</li></ol>",
		"- [x] done\n- [ ] todo":            `<ul><li class="task done"><input type="checkbox" disabled checked> done</li><li class="task"><input type="checkbox" disabled> todo</li></ul>`,
		"> quoted":                          "<blockquote><p>quoted</p></blockquote>",
		"---":                               "<hr>",
		"line one\nline two":                "<p>line one<br>line two</p>",
		"snake_case_word stays":             "<p>snake_case_word stays</p>",
		"an _em_ here":                      "<p>an <em>em</em> here</p>",
		"```go\nfmt.Println(\"<hi>\")\n```": "<pre><code>fmt.Println(&#34;&lt;hi&gt;&#34;)</code></pre>",
		"[docs](https://example.com)":       `<p><a href="https://example.com" target="_blank" rel="noopener noreferrer">docs</a></p>`,
		"see https://example.org/x.":        `<p>see <a href="https://example.org/x" target="_blank" rel="noopener noreferrer">https://example.org/x</a>.</p>`,
	}
	for in, want := range cases {
		if got := string(Render(in)); got != want {
			t.Errorf("Render(%q)\n got  %s\n want %s", in, got, want)
		}
	}
}

func TestNestedList(t *testing.T) {
	got := string(Render("- a\n  - b\n- c"))
	want := "<ul><li>a<ul><li>b</li></ul></li><li>c</li></ul>"
	if got != want {
		t.Fatalf("nested list\n got  %s\n want %s", got, want)
	}
}

// Hostile input must never produce live markup or an executable link.
func TestRenderIsSafe(t *testing.T) {
	hostile := []string{
		`<script>alert(1)</script>`,
		`<img src=x onerror=alert(2)>`,
		`[x](javascript:alert(3))`,
		`[x](data:text/html;base64,PHNjcmlwdD4=)`,
		`**<b onclick=alert(4)>**`,
		"`</code><script>alert(5)</script>`",
		"```\n</code></pre><script>alert(6)</script>\n```",
		`[a](https://x.com" onmouseover="alert(7))`,
		`> <iframe src=javascript:alert(8)>`,
		`- <style>*{display:none}</style>`,
		"# <svg onload=alert(9)>",
	}
	for _, in := range hostile {
		out := string(Render(in))
		for _, bad := range []string{"<script", "<img", "<iframe", "<style", "<svg", "<b ", "href=\"javascript", "href=\"data:"} {
			if strings.Contains(strings.ToLower(out), bad) {
				t.Errorf("Render(%q) leaked %q:\n%s", in, bad, out)
			}
		}
		// an attribute-breaking quote must be escaped inside href
		if strings.Contains(out, `" onmouseover`) {
			t.Errorf("Render(%q) allowed attribute injection:\n%s", in, out)
		}
	}
}

func TestPlainAndTasks(t *testing.T) {
	if got := Plain("## Goal\n\nShip **markdown** for `notes`."); got != "Ship markdown for notes." {
		t.Errorf("Plain prefers body text over heading, got %q", got)
	}
	if got := Plain("## Only heading"); got != "Only heading" {
		t.Errorf("Plain heading fallback got %q", got)
	}
	if got := Plain("- [ ] a [link](http://x.y)"); got != "a link" {
		t.Errorf("Plain strips list/link markup, got %q", got)
	}
	if d, tot := Tasks("- [x] a\n- [ ] b\n  - [X] c\n- plain"); d != 2 || tot != 3 {
		t.Errorf("Tasks = %d/%d, want 2/3", d, tot)
	}
	if got := Plain(""); got != "" {
		t.Errorf("empty Plain = %q", got)
	}
}

func TestEmpty(t *testing.T) {
	if got := Render(""); got != "" {
		t.Fatalf("empty input should render nothing, got %q", got)
	}
}
