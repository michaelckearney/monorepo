package record

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// describe is a step as a person reads it, in plain words: "Type “Buy milk”
// in New item", "Click Add", "Press Space". It is the caption in the video,
// the line in the step list and the report, and the step in cut's errors.
func describe(st step) string {
	switch st.Kind {
	case "action":
		if st.Caption != "" {
			return st.Caption
		}
		// Recorded before actions had captions: the verb alone.
		if v, ok := verbs[strings.Fields(st.Command + " ")[0]]; ok {
			return v
		}
		return "Act on the page"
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

// verbs names an action by its command alone.
var verbs = map[string]string{
	"click": "Click", "dblclick": "Double-click", "fill": "Type", "type": "Type",
	"press": "Press a key", "hover": "Point", "select": "Choose an option",
	"check": "Check", "uncheck": "Uncheck", "drag": "Drag", "drop": "Drop",
	"upload": "Upload", "mousewheel": "Scroll",
	"dialog-accept": "Accept the dialog", "dialog-dismiss": "Dismiss the dialog",
}

// captionFor is an action in plain words, from the command the agent typed
// and the screen list it acted on, which names each element by its ref.
func captionFor(verb string, args []string, snapshot string) string {
	pos, flags := splitFlags(args)
	arg := func(i int) string {
		if i < len(pos) {
			return pos[i]
		}
		return ""
	}
	el := func(i int) string { return elementName(snapshot, arg(i)) }
	rest := func(i int) string {
		if i < len(pos) {
			return strings.Join(pos[i:], " ")
		}
		return ""
	}
	var c string
	switch verb {
	case "click":
		how := map[string]string{"right": "Right-click", "middle": "Middle-click"}[arg(1)]
		if how == "" {
			how = "Click"
		}
		if mods := flags["modifiers"]; len(mods) > 0 {
			for i, m := range mods {
				mods[i] = keyName(m)
			}
			how = strings.Join(mods, "+") + "-" + strings.ToLower(how)
		}
		c = how + " " + el(0)
	case "dblclick":
		c = "Double-click " + el(0)
	case "fill":
		if text := rest(1); text != "" {
			c = fmt.Sprintf("Type “%s” in %s", text, el(0))
		} else {
			c = "Clear " + el(0)
		}
	case "type":
		c = fmt.Sprintf("Type “%s”", rest(0))
		if name := activeName(snapshot); name != "" {
			c += " in " + name
		}
	case "press":
		c = "Press " + keyName(arg(0))
	case "hover":
		c = "Point at " + el(0)
	case "select":
		c = fmt.Sprintf("Choose “%s” in %s", rest(1), el(0))
	case "check":
		c = "Check " + el(0)
	case "uncheck":
		c = "Uncheck " + el(0)
	case "drag":
		c = fmt.Sprintf("Drag %s to %s", el(0), el(1))
	case "drop":
		if files := flags["path"]; len(files) > 0 {
			c = fmt.Sprintf("Drop %s on %s", fileNames(files), el(0))
		} else {
			c = "Drop something on " + el(0)
		}
	case "upload":
		c = "Upload " + fileNames(pos)
	case "dialog-accept":
		c = "Accept the dialog"
	case "dialog-dismiss":
		c = "Dismiss the dialog"
	case "mousewheel":
		dx, _ := strconv.ParseFloat(arg(0), 64)
		dy, _ := strconv.ParseFloat(arg(1), 64)
		switch {
		case dy > 0:
			c = "Scroll down"
		case dy < 0:
			c = "Scroll up"
		case dx > 0:
			c = "Scroll right"
		case dx < 0:
			c = "Scroll left"
		default:
			c = "Scroll"
		}
	default:
		c = "Act on the page"
	}
	if flags["submit"] != nil {
		c += ", then press Enter"
	}
	return c
}

// splitFlags separates playwright-cli's --flags from the positional
// arguments; a flag that takes a value has it after = or as the next word.
func splitFlags(args []string) ([]string, map[string][]string) {
	takesValue := map[string]bool{"modifiers": true, "path": true, "data": true}
	var pos []string
	flags := map[string][]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		if !hasVal && takesValue[name] && i+1 < len(args) {
			i++
			val, hasVal = args[i], true
		}
		if hasVal {
			flags[name] = append(flags[name], val)
		} else {
			flags[name] = append(flags[name], "")
		}
	}
	return pos, flags
}

// snapshotLine reads a line of the screen list, such as
// `- textbox "New item" [ref=e7]` or `- generic [ref=e15]: Buy milk`.
var snapshotLine = regexp.MustCompile(`^\s*-\s+'?([a-z]+)(?:\s+("(?:[^"\\]|\\.)*"))?.*?\[ref=([a-z0-9]+)\][^:]*(?::\s*(.*))?$`)

// elementName is what a person sees an element as: its name, else its
// text, else its role. ref is its name in the screen list, such as e7.
func elementName(snapshot, ref string) string {
	for _, l := range strings.Split(snapshot, "\n") {
		m := snapshotLine.FindStringSubmatch(l)
		if m == nil || m[3] != ref {
			continue
		}
		if m[2] != "" {
			if name, err := strconv.Unquote(m[2]); err == nil && name != "" {
				return name
			}
		}
		if text := strings.Trim(strings.TrimSpace(m[4]), `'"`); text != "" {
			return text
		}
		return "the " + roleWords(m[1])
	}
	return "the element"
}

// activeName is the name of the element with the keyboard focus, if it has one.
func activeName(snapshot string) string {
	for _, l := range strings.Split(snapshot, "\n") {
		if m := snapshotLine.FindStringSubmatch(l); m != nil && m[2] != "" && strings.Contains(l, "[active]") {
			if name, err := strconv.Unquote(m[2]); err == nil {
				return name
			}
		}
	}
	return ""
}

func roleWords(role string) string {
	words := map[string]string{
		"textbox": "text box", "searchbox": "search box", "combobox": "list box",
		"listbox": "list box", "spinbutton": "number box", "menuitem": "menu item",
		"listitem": "list item", "radio": "option", "gridcell": "cell",
		"columnheader": "column header", "rowheader": "row header", "treeitem": "item",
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
	if key == "+" {
		return key
	}
	parts := strings.Split(key, "+")
	for i, k := range parts {
		if n, ok := names[k]; ok {
			parts[i] = n
		}
	}
	return strings.Join(parts, "+")
}

// fileNames is files by their base names.
func fileNames(files []string) string {
	names := make([]string, len(files))
	for i, f := range files {
		names[i] = filepath.Base(f)
	}
	switch len(names) {
	case 0:
		return "a file"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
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
