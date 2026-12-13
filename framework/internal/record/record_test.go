package record

import (
	"strings"
	"testing"
)

func TestFriendly(t *testing.T) {
	for code, want := range map[string]string{
		"await page.getByRole('button', { name: 'Greet' }).click();": "getByRole('button', { name: 'Greet' }).click()",
		"// Press Enter\nawait page.keyboard.press('Enter')":         "keyboard.press('Enter')",
	} {
		if got := friendly(code); got != want {
			t.Errorf("friendly(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestCheckQuotesText(t *testing.T) {
	got := check("see", `Say "hi" it's`)
	if !strings.Contains(got, `getByText("Say \"hi\" it's")`) || !strings.Contains(got, `"visible"`) {
		t.Errorf("see: %s", got)
	}
	if got := check("not-see", "x"); !strings.Contains(got, `"hidden"`) {
		t.Errorf("not-see: %s", got)
	}
}

func TestShotName(t *testing.T) {
	if got := shotName(3, "Saved invoice, in the list!"); got != "03-saved-invoice-in-the-list.png" {
		t.Errorf("shotName: %q", got)
	}
}

func TestRefsIncludeReloadedPages(t *testing.T) {
	for _, r := range []string{"e7", "f1e7"} {
		if !ref.MatchString(r) {
			t.Errorf("%s is not taken as an element reference", r)
		}
	}
}

func TestDialogAnsweredBeforeTheStepThatOpensIt(t *testing.T) {
	all := []step{{Command: "click e3"}, {Command: "dialog-dismiss"}}
	if accept, ok := dialogAfter(all, 0); !ok || accept {
		t.Errorf("dialogAfter: accept=%v ok=%v, want a dismiss", accept, ok)
	}
	if _, ok := dialogAfter(all, 1); ok {
		t.Error("the last step has no dialog after it")
	}
}

func TestSpan(t *testing.T) {
	for _, c := range []struct {
		s        string
		from, to int
	}{{"", 1, 5}, {"3", 3, 3}, {"2-4", 2, 4}, {" 1 - 5 ", 1, 5}} {
		if from, to, err := span(c.s, 5); err != nil || from != c.from || to != c.to {
			t.Errorf("span(%q) = %d, %d, %v", c.s, from, to, err)
		}
	}
	for _, s := range []string{"0", "4-2", "6", "a-b"} {
		if _, _, err := span(s, 5); err == nil {
			t.Errorf("span(%q): no error", s)
		}
	}
}

func TestCaptionIsEscaped(t *testing.T) {
	if h := captionHTML("Type “<b>&</b>”"); !strings.Contains(h, "“&lt;b&gt;&amp;&lt;/b&gt;”") {
		t.Errorf("captionHTML: %s", h)
	}
	code := captionCode("Press Space", "await page.keyboard.press('Space');")
	if !strings.Contains(code, "await page.keyboard.press('Space');") {
		t.Errorf("captionCode: %s", code)
	}
}

// screen is a screen list as the recorder keeps it.
const screen = `- main [ref=e3]:
  - heading "To-do" [level=1] [ref=e5]
  - generic [ref=e6]:
    - textbox "New item" [active] [ref=e7]:
      - /placeholder: Something to do
    - button "Add" [ref=e9] [cursor=pointer]
    - combobox "Size" [ref=e10]
  - list "Items" [ref=e11]:
    - listitem [ref=e12]:
      - checkbox "Buy milk" [ref=e14] [cursor=pointer]
      - generic [ref=e15]: Buy milk
      - button "Say \"hi\"" [ref=f1e16] [cursor=pointer]
      - button [ref=e17]
`

func TestCaptionInPlainWords(t *testing.T) {
	for _, c := range []struct{ command, want string }{
		{"fill e7 Buy milk", "Type “Buy milk” in New item"},
		{"fill e7 Buy milk --submit", "Type “Buy milk” in New item, then press Enter"},
		{"fill e7", "Clear New item"},
		{"type Walk the dog", "Type “Walk the dog” in New item"},
		{"click e9", "Click Add"},
		{"click e9 right", "Right-click Add"},
		{"click e9 --modifiers=Shift", "Shift-click Add"},
		{"click e15", "Click Buy milk"},
		{"click f1e16", `Click Say "hi"`},
		{"click e17", "Click the button"},
		{"click e99", "Click the element"},
		{"dblclick e15", "Double-click Buy milk"},
		{"check e14", "Check Buy milk"},
		{"uncheck e14", "Uncheck Buy milk"},
		{"select e10 Large", "Choose “Large” in Size"},
		{"press Space", "Press Space"},
		{"press Control+a", "Press Ctrl+a"},
		{"press ArrowDown", "Press Down arrow"},
		{"hover e9", "Point at Add"},
		{"drag e15 e11", "Drag Buy milk to Items"},
		{"drop e11 --path /x/a.png", "Drop a.png on Items"},
		{"upload /x/a.png /x/b.pdf", "Upload a.png and b.pdf"},
		{"mousewheel 0 300", "Scroll down"},
		{"mousewheel 0 -300", "Scroll up"},
		{"dialog-accept", "Accept the dialog"},
		{"dialog-dismiss", "Dismiss the dialog"},
	} {
		f := strings.Fields(c.command)
		if got := captionFor(f[0], f[1:], screen); got != c.want {
			t.Errorf("%s: caption %q, want %q", c.command, got, c.want)
		}
	}
}

func TestDescribe(t *testing.T) {
	for _, c := range []struct {
		st   step
		want string
	}{
		{step{Kind: "action", Command: "fill e7 Buy milk", Caption: "Type “Buy milk” in New item"}, "Type “Buy milk” in New item"},
		// Recorded before steps had captions.
		{step{Kind: "action", Command: "click e9", Code: "await page.getByRole('button', { name: 'Add' }).click();"}, "Click"},
		{step{Kind: "see", Text: "1 left"}, "See “1 left” on screen"},
		{step{Kind: "not-see", Text: "Buy milk"}, "See that “Buy milk” is not on screen"},
		{step{Kind: "shot", Text: "Both items"}, "Screenshot: Both items"},
		{step{Kind: "restart", Command: "restart"}, "Quit and reopen the app"},
	} {
		if got := describe(c.st); got != c.want {
			t.Errorf("describe(%+v) = %q, want %q", c.st, got, c.want)
		}
	}
}
