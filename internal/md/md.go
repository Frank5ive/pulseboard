// Package md renders a safe subset of Markdown to HTML.
//
// Every piece of user text is HTML-escaped before it is placed in the output, and
// only a fixed set of tags is ever emitted, so rendering untrusted notes cannot
// inject markup or script. Raw HTML in the source is shown as literal text, and
// only http, https and mailto links become clickable.
//
// Supported: headings, paragraphs, **bold**, *italic*, ~~strike~~, `code`, fenced
// code, blockquotes, bullet/numbered/nested lists, task lists, rules and links.
package md

import (
	"html"
	"html/template"
	"regexp"
	"strings"
)

var (
	safeURL   = regexp.MustCompile(`(?i)^(https?://|mailto:)`)
	reFence   = regexp.MustCompile("^(```|~~~)\\s*[\\w+-]*\\s*$")
	reHeading = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*#*\s*$`)
	reQuote   = regexp.MustCompile(`^\s*>`)
	reItem    = regexp.MustCompile(`^(\s*)([-*+]|\d+[.)])\s+(?:\[([ xX])\]\s+)?(.*)$`)
	reBlock   = regexp.MustCompile("^(#{1,6}\\s|```|~~~|\\s*>|\\s*([-*+]|\\d+[.)])\\s)")
	reTask    = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+\[([ xX])\]`)

	reCode   = regexp.MustCompile("`([^`\n]+)`")
	reLink   = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\s]+)\)`)
	reBold   = regexp.MustCompile(`\*\*([^*\n]+?)\*\*|__([^_\n]+?)__`)
	reStrike = regexp.MustCompile(`~~([^~\n]+?)~~`)
	reStar   = regexp.MustCompile(`\*([^*\s][^*\n]*?)\*`)
	reUnder  = regexp.MustCompile(`(^|[^\w])_([^_\s][^_\n]*?)_($|[^\w])`)
	reAuto   = regexp.MustCompile(`https?://[^\s<>()]+[^\s<>().,;:!?'"]`)
)

// match is one inline construct found in a string: [start,end) and its HTML.
type match struct {
	start, end int
	html       string
}

// Render converts markdown to safe HTML.
func Render(src string) template.HTML {
	lines := strings.Split(strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n"), "\n")
	return template.HTML(blocks(lines)) //nolint:gosec // every text node is escaped below
}

func blocks(lines []string) string {
	var b strings.Builder
	for i := 0; i < len(lines); {
		line := lines[i]
		switch {
		case strings.TrimSpace(line) == "":
			i++
		case reFence.MatchString(line):
			fence := line[:3]
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(lines[i], fence); i++ {
				code = append(code, lines[i])
			}
			i++
			b.WriteString("<pre><code>" + html.EscapeString(strings.Join(code, "\n")) + "</code></pre>")
		case reHeading.MatchString(line):
			m := reHeading.FindStringSubmatch(line)
			lvl := len(m[1]) + 2 // # becomes h3 so the page's own headings stay on top
			if lvl > 6 {
				lvl = 6
			}
			b.WriteString("<h" + string(rune('0'+lvl)) + ">" + inline(m[2]) + "</h" + string(rune('0'+lvl)) + ">")
			i++
		case isRule(line):
			b.WriteString("<hr>")
			i++
		case reQuote.MatchString(line):
			var q []string
			for ; i < len(lines) && reQuote.MatchString(lines[i]); i++ {
				q = append(q, strings.TrimPrefix(strings.TrimLeft(lines[i], " \t")[1:], " "))
			}
			b.WriteString("<blockquote>" + blocks(q) + "</blockquote>")
		case reItem.MatchString(line):
			var items []item
			for ; i < len(lines) && reItem.MatchString(lines[i]); i++ {
				g := reItem.FindStringSubmatch(lines[i])
				items = append(items, item{
					indent: len(strings.ReplaceAll(g[1], "\t", "  ")), ordered: g[2][0] >= '0' && g[2][0] <= '9',
					task: g[3] != "", done: strings.EqualFold(g[3], "x"), text: g[4],
				})
			}
			b.WriteString(buildList(items))
		default:
			para := []string{strings.TrimSpace(line)}
			for i++; i < len(lines) && strings.TrimSpace(lines[i]) != "" && !reBlock.MatchString(lines[i]); i++ {
				para = append(para, strings.TrimSpace(lines[i]))
			}
			for k := range para {
				para[k] = inline(para[k])
			}
			b.WriteString("<p>" + strings.Join(para, "<br>") + "</p>")
		}
	}
	return b.String()
}

func isRule(line string) bool {
	s := strings.ReplaceAll(strings.TrimSpace(line), " ", "")
	if len(s) < 3 || (s[0] != '-' && s[0] != '*' && s[0] != '_') {
		return false
	}
	return strings.Trim(s, string(s[0])) == ""
}

// ---------- lists ----------

type item struct {
	indent        int
	ordered, task bool
	done          bool
	text          string
}

type listNode struct {
	ordered bool
	items   []*listItem
}
type listItem struct {
	html  string
	class string
	child *listNode
}

func buildList(items []item) string {
	top := &listNode{ordered: items[0].ordered}
	type frame struct {
		indent int
		node   *listNode
		last   *listItem
	}
	stack := []*frame{{indent: items[0].indent, node: top}}
	for _, it := range items {
		cur := stack[len(stack)-1]
		if it.indent > cur.indent+1 && cur.last != nil { // deeper: nest under the previous item
			n := &listNode{ordered: it.ordered}
			cur.last.child = n
			cur = &frame{indent: it.indent, node: n}
			stack = append(stack, cur)
		} else {
			for len(stack) > 1 && it.indent < cur.indent-1 {
				stack = stack[:len(stack)-1]
				cur = stack[len(stack)-1]
			}
		}
		li := &listItem{html: inline(it.text)}
		if it.task {
			box := `<input type="checkbox" disabled`
			li.class = ` class="task"`
			if it.done {
				box += " checked"
				li.class = ` class="task done"`
			}
			li.html = box + `> ` + li.html
		}
		cur.node.items = append(cur.node.items, li)
		cur.last = li
	}
	return renderList(top)
}

func renderList(n *listNode) string {
	tag := "ul"
	if n.ordered {
		tag = "ol"
	}
	var b strings.Builder
	b.WriteString("<" + tag + ">")
	for _, li := range n.items {
		b.WriteString("<li" + li.class + ">" + li.html)
		if li.child != nil {
			b.WriteString(renderList(li.child))
		}
		b.WriteString("</li>")
	}
	b.WriteString("</" + tag + ">")
	return b.String()
}

// ---------- inline ----------

func inline(s string) string {
	var b strings.Builder
	for s != "" {
		best := findBest(s)
		if best == nil {
			b.WriteString(html.EscapeString(s))
			break
		}
		b.WriteString(html.EscapeString(s[:best.start]))
		b.WriteString(best.html)
		s = s[best.end:]
	}
	return b.String()
}

// findBest returns the earliest inline construct in s (ties go to the first rule).
func findBest(s string) *match {
	var best *match
	consider := func(m *match) {
		if m != nil && (best == nil || m.start < best.start) {
			best = m
		}
	}
	if m := reCode.FindStringSubmatchIndex(s); m != nil {
		consider(&match{m[0], m[1], "<code>" + html.EscapeString(s[m[2]:m[3]]) + "</code>"})
	}
	if m := reLink.FindStringSubmatchIndex(s); m != nil {
		text, href := s[m[2]:m[3]], s[m[4]:m[5]]
		if safeURL.MatchString(href) {
			consider(&match{m[0], m[1], anchor(href, inline(text))})
		} else { // unsafe scheme: keep it as literal text
			consider(&match{m[0], m[1], html.EscapeString(s[m[0]:m[1]])})
		}
	}
	if m := reBold.FindStringSubmatchIndex(s); m != nil {
		g := m[2]
		if g < 0 {
			g = m[4]
			consider(&match{m[0], m[1], "<strong>" + inline(s[g:m[5]]) + "</strong>"})
		} else {
			consider(&match{m[0], m[1], "<strong>" + inline(s[g:m[3]]) + "</strong>"})
		}
	}
	if m := reStrike.FindStringSubmatchIndex(s); m != nil {
		consider(&match{m[0], m[1], "<del>" + inline(s[m[2]:m[3]]) + "</del>"})
	}
	if m := reStar.FindStringSubmatchIndex(s); m != nil {
		consider(&match{m[0], m[1], "<em>" + inline(s[m[2]:m[3]]) + "</em>"})
	}
	if m := reUnder.FindStringSubmatchIndex(s); m != nil { // keep the boundary characters out of the match
		consider(&match{m[4] - 1, m[5] + 1, "<em>" + inline(s[m[4]:m[5]]) + "</em>"})
	}
	if m := reAuto.FindStringIndex(s); m != nil {
		consider(&match{m[0], m[1], anchor(s[m[0]:m[1]], html.EscapeString(s[m[0]:m[1]]))})
	}
	return best
}

func anchor(href, inner string) string {
	return `<a href="` + html.EscapeString(href) + `" target="_blank" rel="noopener noreferrer">` + inner + `</a>`
}

// ---------- helpers for cards ----------

var (
	rePlainHead  = regexp.MustCompile(`^\s*#{1,6}\s`)
	rePlainStrip = regexp.MustCompile(`^\s*(#{1,6}|>|[-*+]|\d+[.)])\s+(\[[ xX]\]\s+)?`)
	rePlainLink  = regexp.MustCompile(`!?\[([^\]]*)\]\([^)]*\)`)
	rePlainMark  = regexp.MustCompile("[*_~`]")
)

// Plain returns a one-line plain-text preview: markup removed, the first
// non-heading line preferred, falling back to a heading.
func Plain(src string) string {
	heading := ""
	for _, raw := range strings.Split(src, "\n") {
		t := rePlainStrip.ReplaceAllString(raw, "")
		if i := strings.Index(t, "```"); i >= 0 {
			t = t[:i]
		}
		t = rePlainMark.ReplaceAllString(rePlainLink.ReplaceAllString(t, "$1"), "")
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if !rePlainHead.MatchString(raw) {
			return t
		}
		if heading == "" {
			heading = t
		}
	}
	return heading
}

// Tasks counts checklist items: how many are done out of how many.
func Tasks(src string) (done, total int) {
	for _, l := range strings.Split(src, "\n") {
		if m := reTask.FindStringSubmatch(l); m != nil {
			total++
			if m[1] != " " {
				done++
			}
		}
	}
	return
}
