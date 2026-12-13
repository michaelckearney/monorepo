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

func TestDescribeInPlainWords(t *testing.T) {
	for _, c := range []struct{ command, code, want string }{
		{"fill e7 Buy milk", "await page.getByRole('textbox', { name: 'New item' }).fill('Buy milk');", "Type “Buy milk” in New item"},
		{"fill e7", "await page.getByRole('textbox', { name: 'New item' }).fill('');", "Clear New item"},
		{"click e9", "await page.getByRole('button', { name: 'Add' }).click();", "Click Add"},
		{"click e9 right", "await page.getByRole('button', { name: 'Add', exact: true }).click({ button: 'right' });", "Right-click Add"},
		{"click e9", "await page.getByRole('link', { name: 'Open' }).click({ modifiers: ['Shift'] });", "Shift-click Open"},
		{"dblclick e9", "await page.getByText('Buy milk').dblclick();", "Double-click Buy milk"},
		{"check e14", "await page.getByRole('checkbox', { name: 'Buy milk' }).check();", "Check Buy milk"},
		{"uncheck e14", "await page.getByRole('checkbox', { name: 'Buy milk' }).uncheck();", "Uncheck Buy milk"},
		{"select e4 Large", "await page.getByLabel('Size').selectOption('Large');", "Choose “Large” in Size"},
		{"select e4 a b", "await page.getByRole('listbox', { name: 'Tags' }).selectOption(['Home', 'Work']);", "Choose “Home” and “Work” in Tags"},
		{"press Space", "// Press Space\nawait page.keyboard.press('Space');", "Press Space"},
		{"press Control+a", "// Press Control+a\nawait page.keyboard.press('Control+a');", "Press Ctrl+a"},
		{"press e7 Enter", "await page.getByRole('textbox', { name: 'New item' }).press('Enter');", "Press Enter in New item"},
		{"type Walk the dog", "// Press Walk the dog\nawait page.keyboard.type('Walk the dog');", "Type “Walk the dog”"},
		{"type hi --submit", "// Press hi\nawait page.keyboard.type('hi');\nawait page.keyboard.press('Enter');", "Type “hi”, then press Enter"},
		{"hover e21", "await page.getByRole('button', { name: 'Remove Walk the dog' }).hover();", "Point at Remove Walk the dog"},
		{"drag e1 e2", "await page.getByText('Buy milk').dragTo(page.getByRole('list', { name: 'Done' }));", "Drag Buy milk to Done"},
		{"upload /x/a.png", "await fileChooser.setFiles([\"/x/a.png\"])", "Upload a.png"},
		{"drop e3 /x/a.png", "await page.getByRole('region', { name: 'Photos' }).drop({ files: '/x/a.png' });", "Drop a.png on Photos"},
		{"mousewheel 0 300", "// Scroll mouse wheel\nawait page.mouse.wheel(0, 300);", "Scroll down"},
		{"dialog-accept", "", "Accept the dialog"},
		{"dialog-dismiss", "", "Dismiss the dialog"},
		{"click e3", "await page.getByRole('button').click();", "Click the button"},
		{"click e3", "await page.locator('#go').click();", "Click the element"},
		{"click e3", "await page.getByRole('listitem').filter({ hasText: 'Buy milk' }).getByRole('button', { name: 'Remove' }).click();", "Click Remove"},
		{"click e3", "await page.getByRole('button', { name: 'Don\\'t save' }).click();", "Click Don't save"},
		{"click e3", "await page.getByRole('button', { name: /^Add$/ }).click();", "Click ^Add$"},
		{"click e3", "await page.frobnicate();", "Click"},
	} {
		got := describe(step{Command: c.command, Kind: "action", Code: c.code})
		if got != c.want {
			t.Errorf("%s: describe = %q, want %q", c.code, got, c.want)
		}
		for _, code := range []string{"getBy", "page.", "('", "locator("} {
			if strings.Contains(got, code) {
				t.Errorf("%s: %q reads as code", c.code, got)
			}
		}
	}
	for _, c := range []struct {
		st   step
		want string
	}{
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

func TestCaptionIsEscaped(t *testing.T) {
	if h := captionHTML("Type “<b>&</b>”"); !strings.Contains(h, "“&lt;b&gt;&amp;&lt;/b&gt;”") {
		t.Errorf("captionHTML: %s", h)
	}
	code := captionCode("Press Space", "await page.keyboard.press('Space');")
	if !strings.Contains(code, "await page.keyboard.press('Space');") {
		t.Errorf("captionCode: %s", code)
	}
}
