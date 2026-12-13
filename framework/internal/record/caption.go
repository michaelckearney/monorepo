package record

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"path"
	"strings"
	"unicode"
)

// describe is a step as a person reads it, in plain words: "Type “Buy milk”
// in New item", "Click Add", "Press Space". It is the caption in the video,
// the line in the step list and the report, and the step in cut's errors.
// Element references mean nothing after the session, so an element is named
// by what a person sees: its label or name, from the locator it resolved to.
func describe(st step) string {
	switch st.Kind {
	case "action":
		return describeAction(st)
	case "see":
		return fmt.Sprintf("See “%s” on screen", st.Text)
	case "not-see":
		return fmt.Sprintf("See that “%s” is not on screen", st.Text)
	case "shot":
		return "Screenshot: " + st.Text
	case "restart":
		return "Quit and reopen the app"
	default:
		return st.Command
	}
}

// describeAction reads the Playwright code an action ran. Code it does not
// know is described by the command's verb, never shown as code.
func describeAction(st step) string {
	verb := strings.Fields(st.Command + " ")[0]
	switch verb {
	case "dialog-accept":
		return "Accept the dialog"
	case "dialog-dismiss":
		return "Dismiss the dialog"
	}
	var parts []string
	for _, stmt := range statements(st.Code) {
		if d := describeStatement(stmt); d != "" {
			parts = append(parts, d)
		}
	}
	if len(parts) == 0 {
		return fallback(verb)
	}
	// type --submit runs the typing, then Enter.
	out := parts[0]
	for _, p := range parts[1:] {
		out += ", then " + lowerFirst(p)
	}
	return out
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToLower(r[0])
	return string(r)
}

// fallback names an action by its command alone.
func fallback(verb string) string {
	words := map[string]string{
		"click": "Click", "dblclick": "Double-click", "fill": "Type", "type": "Type",
		"press": "Press a key", "hover": "Point", "select": "Choose an option",
		"check": "Check a box", "uncheck": "Uncheck a box", "drag": "Drag",
		"drop": "Drop a file", "upload": "Upload a file", "mousewheel": "Scroll",
	}
	if w, ok := words[verb]; ok {
		return w
	}
	return "Act on the page"
}

// statements splits code into its statements, without comments, "await"
// or the semicolon.
func statements(code string) []string {
	var out []string
	for _, l := range strings.Split(code, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "//") {
			continue
		}
		l = strings.TrimSuffix(strings.TrimPrefix(l, "await "), ";")
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

func describeStatement(stmt string) string {
	subject, chain := "", calls(nil)
	switch {
	case strings.HasPrefix(stmt, "page."):
		subject, chain = "page", parseChain(stmt[len("page."):])
	case strings.HasPrefix(stmt, "fileChooser."):
		subject, chain = "fileChooser", parseChain(stmt[len("fileChooser."):])
	default:
		return ""
	}
	if len(chain) == 0 {
		return ""
	}
	last := chain[len(chain)-1]
	if subject == "fileChooser" {
		if last.name == "setFiles" {
			return "Upload " + fileNames(last.args)
		}
		return ""
	}
	if len(chain) == 2 && chain[0].name == "keyboard" {
		s, _ := firstString(last.args)
		switch last.name {
		case "press":
			return "Press " + keyName(s)
		case "type", "insertText":
			return fmt.Sprintf("Type “%s”", s)
		}
		return ""
	}
	if len(chain) == 2 && chain[0].name == "mouse" && last.name == "wheel" {
		var dx, dy float64
		fmt.Sscanf(strings.ReplaceAll(last.args, " ", ""), "%g,%g", &dx, &dy)
		switch {
		case dy > 0:
			return "Scroll down"
		case dy < 0:
			return "Scroll up"
		case dx > 0:
			return "Scroll right"
		case dx < 0:
			return "Scroll left"
		}
		return "Scroll"
	}
	what := element(chain[:len(chain)-1])
	s, _ := firstString(last.args)
	switch last.name {
	case "click":
		opts := last.args
		how := "Click"
		switch option(opts, "button") {
		case "right":
			how = "Right-click"
		case "middle":
			how = "Middle-click"
		}
		if mods := modifiers(opts); mods != "" {
			how = mods + "-" + lowerFirst(how)
		}
		return how + " " + what
	case "dblclick":
		return "Double-click " + what
	case "fill":
		if s == "" {
			return "Clear " + what
		}
		return fmt.Sprintf("Type “%s” in %s", s, what)
	case "pressSequentially", "type":
		return fmt.Sprintf("Type “%s” in %s", s, what)
	case "press":
		return fmt.Sprintf("Press %s in %s", keyName(s), what)
	case "check":
		return "Check " + what
	case "uncheck":
		return "Uncheck " + what
	case "setChecked":
		if strings.TrimSpace(last.args) == "false" {
			return "Uncheck " + what
		}
		return "Check " + what
	case "hover":
		return "Point at " + what
	case "selectOption":
		return fmt.Sprintf("Choose %s in %s", quotedList(last.args), what)
	case "setInputFiles":
		return fmt.Sprintf("Upload %s to %s", fileNames(last.args), what)
	case "drop":
		if strings.Contains(last.args, "files:") {
			return fmt.Sprintf("Drop %s on %s", fileNames(last.args), what)
		}
		return "Drop something on " + what
	case "dragTo":
		to := strings.TrimPrefix(strings.TrimSpace(last.args), "page.")
		return fmt.Sprintf("Drag %s to %s", what, element(parseChain(to)))
	}
	return ""
}

// element names the element a locator chain finds, as a person sees it:
// the last name or text in the chain, else its role, else "the element".
func element(chain calls) string {
	name, role := "", ""
	for _, c := range chain {
		s, ok := firstString(c.args)
		switch c.name {
		case "getByRole":
			role, name = s, option(c.args, "name")
		case "getByText", "getByLabel", "getByPlaceholder", "getByAltText", "getByTitle":
			if ok {
				name, role = s, ""
			}
		case "filter":
			if t := option(c.args, "hasText"); t != "" && name == "" {
				name = t
			}
		case "locator", "getByTestId":
			name, role = "", ""
		}
	}
	switch {
	case name != "":
		return name
	case role != "":
		return "the " + roleWords(role)
	}
	return "the element"
}

func roleWords(role string) string {
	words := map[string]string{
		"textbox": "text box", "searchbox": "search box", "combobox": "list box",
		"listbox": "list box", "spinbutton": "number box", "menuitem": "menu item",
		"listitem": "list item", "menuitemcheckbox": "menu item", "menuitemradio": "menu item",
		"radio": "option", "tabpanel": "tab", "gridcell": "cell", "columnheader": "column header",
		"rowheader": "row header", "treeitem": "item",
	}
	if w, ok := words[role]; ok {
		return w
	}
	return role
}

// keyName is a key as it is printed on a keyboard.
func keyName(key string) string {
	names := map[string]string{
		" ": "Space", "ArrowUp": "Up arrow", "ArrowDown": "Down arrow",
		"ArrowLeft": "Left arrow", "ArrowRight": "Right arrow", "ControlOrMeta": "Ctrl",
		"Control": "Ctrl", "Escape": "Esc", "PageUp": "Page Up", "PageDown": "Page Down",
	}
	var out []string
	parts := strings.Split(key, "+")
	if key == "+" {
		parts = []string{"+"}
	}
	for _, k := range parts {
		if n, ok := names[k]; ok {
			k = n
		}
		out = append(out, k)
	}
	return strings.Join(out, "+")
}

func modifiers(opts string) string {
	i := strings.Index(opts, "modifiers:")
	if i < 0 {
		return ""
	}
	rest := opts[i:]
	end := strings.Index(rest, "]")
	if end < 0 {
		return ""
	}
	var mods []string
	for _, s := range strings_(rest[:end]) {
		mods = append(mods, keyName(s))
	}
	return strings.Join(mods, "+")
}

// quotedList is the options of a selectOption, each in quotes.
func quotedList(args string) string {
	vals := strings_(args)
	for i, v := range vals {
		vals[i] = "“" + v + "”"
	}
	switch len(vals) {
	case 0:
		return "an option"
	case 1:
		return vals[0]
	}
	return strings.Join(vals[:len(vals)-1], ", ") + " and " + vals[len(vals)-1]
}

// fileNames is the files in args, by their base names.
func fileNames(args string) string {
	files := strings_(args)
	for i, f := range files {
		files[i] = path.Base(f)
	}
	switch len(files) {
	case 0:
		return "a file"
	case 1:
		return files[0]
	}
	return strings.Join(files[:len(files)-1], ", ") + " and " + files[len(files)-1]
}

// call is one method call in a chain such as getByRole('button').click().
type call struct {
	name string
	args string // the source between its parentheses
}

type calls []call

// parseChain reads a.b(…).c(…) into its calls; a property such as keyboard
// is a call with no arguments.
func parseChain(s string) calls {
	var out calls
	i := 0
	for i < len(s) {
		j := i
		for j < len(s) && (s[j] == '_' || s[j] == '$' || unicode.IsLetter(rune(s[j])) || unicode.IsDigit(rune(s[j]))) {
			j++
		}
		if j == i {
			return out
		}
		c := call{name: s[i:j]}
		if j < len(s) && s[j] == '(' {
			end := matching(s, j)
			if end < 0 {
				return out
			}
			c.args = s[j+1 : end]
			j = end + 1
		}
		out = append(out, c)
		if j >= len(s) || s[j] != '.' {
			return out
		}
		i = j + 1
	}
	return out
}

// matching finds the parenthesis that closes the one at open, skipping
// strings and nested brackets.
func matching(s string, open int) int {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\'', '"', '`':
			_, n := unquote(s[i:])
			if n == 0 {
				return -1
			}
			i += n - 1
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// unquote reads the JavaScript string literal at the start of s, returning
// its value and its length in s; 0 if s starts with none.
func unquote(s string) (string, int) {
	if s == "" || !strings.ContainsRune("'\"`", rune(s[0])) {
		return "", 0
	}
	q := s[0]
	var b strings.Builder
	for i := 1; i < len(s); i++ {
		c := s[i]
		switch {
		case c == q:
			return b.String(), i + 1
		case c == '\\' && i+1 < len(s):
			i++
			switch s[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case 'u':
				var r rune
				if i+4 < len(s) {
					if _, err := fmt.Sscanf(s[i+1:i+5], "%04x", &r); err == nil {
						b.WriteRune(r)
						i += 4
						continue
					}
				}
				b.WriteByte('u')
			default:
				b.WriteByte(s[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0
}

// strings_ is every string literal in src, in order; a regular expression
// such as /Add/i counts as its text.
func strings_(src string) []string {
	var out []string
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\'', '"', '`':
			v, n := unquote(src[i:])
			if n == 0 {
				return out
			}
			out = append(out, v)
			i += n - 1
		case '/':
			if end := strings.IndexByte(src[i+1:], '/'); end >= 0 {
				out = append(out, src[i+1:i+1+end])
				i += end + 1
				for i+1 < len(src) && unicode.IsLetter(rune(src[i+1])) {
					i++
				}
			}
		}
	}
	return out
}

// firstString is the first argument, if it is a string.
func firstString(args string) (string, bool) {
	args = strings.TrimSpace(args)
	if v, n := unquote(args); n > 0 {
		return v, true
	}
	if strings.HasPrefix(args, "/") {
		if s := strings_(args); len(s) > 0 {
			return s[0], true
		}
	}
	return "", false
}

// option is the string value of key in an options object among args.
func option(args, key string) string {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case '\'', '"', '`':
			_, n := unquote(args[i:])
			if n == 0 {
				return ""
			}
			i += n - 1
			continue
		}
		if !strings.HasPrefix(args[i:], key) || (i > 0 && isIdent(args[i-1])) {
			continue
		}
		rest := strings.TrimLeft(args[i+len(key):], " ")
		if !strings.HasPrefix(rest, ":") {
			continue
		}
		rest = strings.TrimSpace(rest[1:])
		if s, ok := firstString(rest); ok {
			return s
		}
		return ""
	}
	return ""
}

func isIdent(c byte) bool {
	return c == '_' || c == '$' || unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c))
}

// captionCode wraps an action's code so the video shows its caption while
// it runs: the caption comes up, the action happens, and it stays a moment
// after. The caption is drawn in Playwright's own overlay, outside the page,
// so nothing the page or a check reads can see it.
func captionCode(caption, code string) string {
	q, _ := json.Marshal(captionHTML(caption))
	return fmt.Sprintf(`const caption = await page.screencast.showOverlay(%s);
try {
await page.waitForTimeout(400);
%s
await page.waitForTimeout(700);
} finally { await caption.dispose(); }`, q, code)
}

func captionHTML(caption string) string {
	return `<div style="position:absolute;left:0;right:0;bottom:24px;display:flex;justify-content:center;pointer-events:none">` +
		`<div style="max-width:80%;padding:10px 20px;border-radius:12px;background:rgba(0,0,0,0.75);color:#fff;` +
		`font:500 20px/1.35 system-ui,-apple-system,'Segoe UI',sans-serif;text-align:center;box-shadow:0 4px 16px rgba(0,0,0,0.3)">` +
		html.EscapeString(caption) + `</div></div>`
}

// showActions has the video point at and outline each action's target,
// without Playwright's callout, which names the action by its locator: the
// caption from captionCode says it in words instead.
func (c cli) showActions(ctx context.Context) {
	c.run(ctx, "video-show-actions", "--duration=800",
		"--title-style=display: none",
		"--highlight-style=outline: 2px solid rgba(37, 99, 235, 0.8); outline-offset: 2px; border-radius: 6px")
}
