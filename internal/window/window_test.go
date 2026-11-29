package window

import "testing"

func sample() Window {
	return Window{ID: "0xaaa", Title: "Example - Mozilla Firefox", AppID: "firefox", Workspace: "3"}
}

func TestFilterListable(t *testing.T) {
	mk := func(id string, mutate func(*Window)) Window {
		w := sample()
		w.ID = id
		if mutate != nil {
			mutate(&w)
		}
		return w
	}
	windows := []Window{
		mk("normal", nil),
		mk("empty", func(w *Window) { w.Title = "" }),
		mk("hidden", func(w *Window) { w.Hidden = true }),
	}
	got := FilterListable(windows, false)
	if len(got) != 1 || got[0].ID != "normal" {
		t.Errorf("default filter = %v, want [normal]", ids(got))
	}
	if gotAll := FilterListable(windows, true); len(gotAll) != 3 {
		t.Errorf("--all filter = %v, want all 3", ids(gotAll))
	}
}

func ids(ws []Window) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.ID
	}
	return out
}

func TestFormatLine(t *testing.T) {
	w := sample()
	cases := []struct {
		format Format
		icon   string
		want   string
	}{
		{FormatShort, "", " 3 Example - Mozilla Firefox\t0xaaa"},
		{FormatFull, "", " 3  Example - Mozilla Firefox - firefox\t0xaaa"},
		{FormatShort, "firefox", " 3 Example - Mozilla Firefox\t0xaaa\x00icon\x1ffirefox"},
		{FormatFull, "firefox", " 3  Example - Mozilla Firefox - firefox\t0xaaa\x00icon\x1ffirefox"},
	}
	for _, c := range cases {
		if got := FormatLine(w, c.format, c.icon); got != c.want {
			t.Errorf("FormatLine(%s, icon=%q) = %q, want %q", c.format, c.icon, got, c.want)
		}
	}
}

func TestFormatLineAlignsWorkspace(t *testing.T) {
	w := sample()
	w.Workspace = "23"
	if got := FormatLine(w, FormatShort, ""); got[:3] != "23 " {
		t.Errorf("2-digit workspace should not be padded: %q", got)
	}
}

func TestFormatLineWithoutWorkspace(t *testing.T) {
	w := sample()
	w.Workspace = ""
	if got, want := FormatLine(w, FormatShort, ""), "Example - Mozilla Firefox\t0xaaa"; got != want {
		t.Errorf("short = %q, want %q", got, want)
	}
	if got, want := FormatLine(w, FormatFull, ""), "Example - Mozilla Firefox - firefox\t0xaaa"; got != want {
		t.Errorf("full = %q, want %q", got, want)
	}
}

func TestIDFromLine(t *testing.T) {
	cases := []struct{ in, want string }{
		{"3 Example - title\t0xabc\n", "0xabc"},
		{"0xabc", "0xabc"},
		{" 1 ~ - foot\t0xaaa\x00icon\x1ffootclient", "0xaaa"},
		{"title only\t42", "42"},
	}
	for _, c := range cases {
		if got := IDFromLine(c.in); got != c.want {
			t.Errorf("IDFromLine(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
