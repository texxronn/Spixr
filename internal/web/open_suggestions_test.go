package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"spixr/internal/config"
	"spixr/internal/scan"
)

func TestOpenAndRootsTraversal(t *testing.T) {
	_, home := setupEnv(t)
	base := t.TempDir()
	rootA := filepath.Join(base, "start")
	rootB := filepath.Join(base, "extra")
	outside := filepath.Join(base, "outside")
	homePic := filepath.Join(home, "pic")

	pngA := writePNG(t, filepath.Join(rootA, "a.png"), 4, 3)
	writePNG(t, filepath.Join(rootA, "sub", "b.png"), 5, 4)
	writeBytes(t, filepath.Join(rootA, "nonimage.txt"), []byte("hello"))
	writePNG(t, filepath.Join(outside, "o.png"), 6, 5)
	writePNG(t, filepath.Join(rootB, "c.png"), 7, 6)
	writeJPEG(t, filepath.Join(rootB, "sub2", "d.jpg"), 8, 7)
	writePNG(t, filepath.Join(homePic, "h.png"), 9, 8)
	if err := os.MkdirAll(filepath.Join(rootA, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootA, "onlylinks"), 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlinks inside allowed roots pointing outside and inside.
	if err := os.Symlink(outside, filepath.Join(rootA, "linkOutDir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "o.png"), filepath.Join(rootA, "linkOutFile.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "o.png"), filepath.Join(rootA, "onlylinks", "out.png")); err != nil {
		t.Fatal(err)
	}

	cfg := testConfig(rootA)
	cfg.Web.Mode = "open"
	cfg.Recursive = true
	cfg.Web.Roots = []string{rootA, rootB, home}
	entries, err := scan.Scan(rootA, scan.Options{Recursive: true, Sort: cfg.Sort})
	if err != nil {
		t.Fatalf("scan: %v", err)
	}
	s, err := New(Options{Config: cfg, RootDir: rootA, Entries: entries})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.Close()
	h := s.Handler()
	st := createSession(t, h, nil)
	if st.Folder != filepath.Clean(rootA) {
		t.Fatalf("folder = %q", st.Folder)
	}
	if st.Current == nil || st.Current.Name != "a.png" || st.Current.Count != 2 {
		t.Fatalf("startup entries not filtered/sorted as expected: %+v", st.Current)
	}
	if st.Snapshot != 1 {
		t.Fatalf("initial snapshot = %d", st.Snapshot)
	}

	// Rotation is reset by open.
	st = mustAct(t, h, st.Session, map[string]any{"action": "rotate", "delta": 90}, nil)
	if st.Current.Rotation != 90 {
		t.Fatalf("rotation setup failed: %+v", st.Current)
	}

	// Open relative subdirectory.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": "sub"}, nil)
	wantFolder := filepath.Join(rootA, "sub")
	if st.Folder != wantFolder || st.Current == nil || st.Current.Name != "b.png" || st.Current.Rotation != 0 || st.Current.Count != 1 {
		t.Fatalf("open sub = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Opened "+wantFolder+"  ·  1 image" || st.Toast.Error {
		t.Errorf("open sub toast = %+v", st.Toast)
	}
	if st.Snapshot != 2 {
		t.Errorf("open sub snapshot = %d, want 2", st.Snapshot)
	}
	// Recents updated with newly opened folder.
	if got := suggestionsFor(t, h, st.Session, "", nil); len(got) == 0 || got[0].Text != wantFolder || !got[0].Recent {
		t.Errorf("recents after open = %+v", got)
	}

	// Open absolute file selects it.
	fileD := filepath.Join(rootB, "sub2", "d.jpg")
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": fileD}, nil)
	if st.Folder != filepath.Dir(fileD) || st.Current == nil || st.Current.Name != "d.jpg" || st.Current.Format != "jpeg" || st.Current.Width != 8 || st.Current.Height != 7 {
		t.Fatalf("open file = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Opened "+filepath.Dir(fileD)+"  ·  1 image" || st.Toast.Error {
		t.Errorf("open file toast = %+v", st.Toast)
	}
	if st.Snapshot != 3 {
		t.Errorf("open file snapshot = %d, want 3", st.Snapshot)
	}

	// Open absolute directory.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": rootB}, nil)
	if st.Folder != filepath.Clean(rootB) || st.Current == nil || st.Current.Name != "c.png" || st.Current.Count != 2 {
		t.Fatalf("open rootB = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Opened "+filepath.Clean(rootB)+"  ·  2 images" {
		t.Errorf("open rootB toast = %+v", st.Toast)
	}
	if st.Snapshot != 4 {
		t.Errorf("open rootB snapshot = %d", st.Snapshot)
	}

	// Relative path resolves against the session's current folder.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": "sub2"}, nil)
	if st.Folder != filepath.Join(rootB, "sub2") || st.Current == nil || st.Current.Name != "d.jpg" {
		t.Fatalf("open relative sub2 = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Snapshot != 5 {
		t.Errorf("snapshot after sub2 = %d", st.Snapshot)
	}

	// Tilde expands via HOME and is allowed when under an allowed root.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": "~/pic"}, nil)
	if st.Folder != filepath.Clean(homePic) || st.Current == nil || st.Current.Name != "h.png" {
		t.Fatalf("open ~/pic = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Opened "+filepath.Clean(homePic)+"  ·  1 image" {
		t.Errorf("open tilde toast = %+v", st.Toast)
	}
	if st.Snapshot != 6 {
		t.Errorf("snapshot after tilde = %d", st.Snapshot)
	}

	// Back to rootA; scan filtering drops the outside symlink file.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": rootA}, nil)
	if st.Folder != filepath.Clean(rootA) || st.Current == nil || st.Current.Name != "a.png" || st.Current.Count != 2 || st.Current.Rotation != 0 {
		t.Fatalf("reopen rootA = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Snapshot != 7 {
		t.Errorf("snapshot after reopen rootA = %d", st.Snapshot)
	}
	// Ensure linkOutFile.png is not among session entries.
	for i := 0; i < 2; i++ {
		if st.Current != nil && st.Current.Name == "linkOutFile.png" {
			t.Fatalf("outside symlink leaked into entries")
		}
		if i == 0 {
			st = mustAct(t, h, st.Session, map[string]any{"action": "next"}, nil)
		}
	}
	st = mustAct(t, h, st.Session, map[string]any{"action": "prev"}, nil)

	// Re-establish rootA baseline for unchanged-state checks.
	code, baseState, raw := getState(t, h, st.Session, nil)
	if code != 200 {
		t.Fatalf("get baseline state = %d %q", code, raw)
	}
	badInputs := []struct {
		value string
		err   string
	}{
		{"   ", "Enter a directory path, for example ~/Pictures"},
		{filepath.Join(rootA, "nope"), "Not found: " + filepath.Join(rootA, "nope")},
		{filepath.Join(rootA, "nonimage.txt"), "Not a supported image or folder: " + filepath.Join(rootA, "nonimage.txt")},
		{outside, "Outside allowed folders: " + filepath.Clean(outside)},
		{filepath.Join(outside, "o.png"), "Outside allowed folders: " + filepath.Join(outside, "o.png")},
		{filepath.Join(rootA, "linkOutDir"), "Outside allowed folders: " + filepath.Join(rootA, "linkOutDir")},
		{filepath.Join(rootA, "linkOutFile.png"), "Outside allowed folders: " + filepath.Join(rootA, "linkOutFile.png")},
		{"../outside", "Outside allowed folders: " + filepath.Clean(outside)},
	}
	for _, tc := range badInputs {
		code, _, raw := act(t, h, baseState.Session, map[string]any{"action": "open", "value": tc.value}, nil)
		if code != http.StatusBadRequest {
			t.Errorf("open %q status = %d body=%s", tc.value, code, raw)
			continue
		}
		var er errorResponse
		if err := json.Unmarshal([]byte(raw), &er); err != nil || er.Error != tc.err {
			t.Errorf("open %q error = %q, want %q", tc.value, raw, tc.err)
		}
		code, after, _ := getState(t, h, baseState.Session, nil)
		if code != 200 || after.Folder != baseState.Folder || after.Snapshot != baseState.Snapshot ||
			after.Revision != baseState.Revision || after.Current == nil || baseState.Current == nil ||
			after.Current.Name != baseState.Current.Name {
			t.Errorf("open %q mutated session: before %+v after %+v", tc.value, baseState, after)
		}
	}

	// Folder containing only an outside-pointing symlink yields an empty state.
	onlyLinks := filepath.Join(rootA, "onlylinks")
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": onlyLinks}, nil)
	if st.Folder != onlyLinks || !st.Empty || st.Current != nil || st.Toast != nil {
		t.Fatalf("open onlylinks = folder %q empty=%v current=%+v toast=%+v", st.Folder, st.Empty, st.Current, st.Toast)
	}
	if st.Snapshot != baseState.Snapshot+1 {
		t.Errorf("onlylinks snapshot = %d, want %d", st.Snapshot, baseState.Snapshot+1)
	}

	// Opening an empty folder also succeeds with empty state and null toast.
	emptyDir := filepath.Join(rootA, "empty")
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": emptyDir}, nil)
	if st.Folder != emptyDir || !st.Empty || st.Current != nil || st.Toast != nil {
		t.Fatalf("open empty = %+v", st)
	}
	// Relative file path from the empty folder opens its parent folder and selects it.
	st = mustAct(t, h, st.Session, map[string]any{"action": "open", "value": "../a.png"}, nil)
	if st.Folder != filepath.Clean(rootA) || st.Current == nil || st.Current.Name != "a.png" || st.Current.Rotation != 0 {
		t.Fatalf("open relative file = folder %q current %+v", st.Folder, st.Current)
	}
	if st.Toast == nil || st.Toast.Text != "Opened "+filepath.Clean(rootA)+"  ·  2 images" || st.Toast.Error {
		t.Errorf("open relative file toast = %+v", st.Toast)
	}
	// Verify served bytes match file.
	rec := imageReq(t, h, http.MethodGet, st.Current.ImageURL, nil, nil)
	if rec.Code != http.StatusOK || string(rec.Body.Bytes()) != string(pngA) {
		t.Errorf("opened image bytes status=%d", rec.Code)
	}
}

func TestRootValidationAndStartupFiltering(t *testing.T) {
	_, home := setupEnv(t)
	base := t.TempDir()
	root := filepath.Join(base, "start")
	writePNG(t, filepath.Join(root, "a.png"), 2, 2)
	other := filepath.Join(base, "other")
	writePNG(t, filepath.Join(other, "o.png"), 2, 2)
	fileAsRoot := filepath.Join(base, "file.txt")
	writeBytes(t, fileAsRoot, []byte("x"))
	missing := filepath.Join(base, "missing")

	makeCfg := func(roots []string) config.Config {
		cfg := testConfig(root)
		cfg.Web.Mode = "open"
		cfg.Web.Roots = roots
		return cfg
	}
	if _, err := New(Options{Config: makeCfg([]string{other}), RootDir: root}); err == nil ||
		!strings.Contains(err.Error(), "startup folder") || !strings.Contains(err.Error(), "outside web.roots") {
		t.Errorf("outside startup error = %v", err)
	}
	for _, roots := range [][]string{{root, missing}, {"   "}, {fileAsRoot}} {
		if _, err := New(Options{Config: makeCfg(roots), RootDir: root}); err == nil || !strings.Contains(err.Error(), "web.roots") {
			t.Errorf("invalid roots %v error = %v", roots, err)
		}
	}
	if _, err := New(Options{Config: makeCfg(nil), RootDir: missing}); err == nil {
		t.Errorf("missing startup dir accepted")
	}

	// Roots support "~" and are deduped/canonicalized.
	homePics := filepath.Join(home, "pics")
	writePNG(t, filepath.Join(homePics, "p.png"), 2, 2)
	s, err := New(Options{Config: makeCfg([]string{"~/pics", filepath.Clean(homePics)}), RootDir: homePics})
	if err != nil {
		t.Fatalf("tilde root New: %v", err)
	}
	if len(s.roots) != 1 {
		t.Errorf("deduped roots = %v, want 1", s.roots)
	}
	s.Close()

	// Startup entries outside roots (including symlinks) are filtered.
	outsideEntry, err := scan.EntryForFile(filepath.Join(other, "o.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "o.png"), filepath.Join(root, "linkOut.png")); err != nil {
		t.Fatal(err)
	}
	insideEntries, err := scan.Scan(root, scan.Options{Sort: "natural"})
	if err != nil {
		t.Fatal(err)
	}
	entries := append(insideEntries, outsideEntry)
	s2, err := New(Options{Config: makeCfg(nil), RootDir: root, Entries: entries})
	if err != nil {
		t.Fatalf("New with filtered entries: %v", err)
	}
	defer s2.Close()
	st := createSession(t, s2.Handler(), nil)
	if st.Current == nil || st.Current.Count != 1 || st.Current.Name != "a.png" {
		t.Fatalf("filtered startup entries state = count %d current %+v", st.Current.Count, st.Current)
	}

	// Startup RootDir may be a symlink inside an allowed root.
	linkRoot := filepath.Join(base, "linkroot")
	if err := os.Symlink(root, linkRoot); err != nil {
		t.Fatal(err)
	}
	linkEntries, err := scan.Scan(linkRoot, scan.Options{Sort: "natural"})
	if err != nil {
		t.Fatal(err)
	}
	s3, err := New(Options{Config: makeCfg([]string{root}), RootDir: linkRoot, Entries: linkEntries})
	if err != nil {
		t.Fatalf("symlink root New: %v", err)
	}
	defer s3.Close()
	st3 := createSession(t, s3.Handler(), nil)
	if st3.Folder != filepath.Clean(linkRoot) || st3.Current == nil || st3.Current.Name != "a.png" {
		t.Errorf("symlink root session = folder %q current %+v", st3.Folder, st3.Current)
	}
	// Opening the canonical path of the same folder is allowed.
	st3 = mustAct(t, s3.Handler(), st3.Session, map[string]any{"action": "open", "value": root}, nil)
	if st3.Folder != filepath.Clean(root) {
		t.Errorf("open canonical folder = %q", st3.Folder)
	}
}

func suggestionsFor(t *testing.T, h http.Handler, sid, input string, cookie *http.Cookie) []suggestionJSON {
	t.Helper()
	target := "/api/sessions/" + sid + "/suggestions?input=" + url.QueryEscape(input)
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, target, nil), cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("suggestions status = %d body=%s", rec.Code, rec.Body.String())
	}
	var resp suggestionsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode suggestions: %v body=%s", err, rec.Body.String())
	}
	if resp.Suggestions == nil {
		t.Fatalf("suggestions JSON null, want []")
	}
	return resp.Suggestions
}

func TestSuggestionsRecentsCompletionsAndFiltering(t *testing.T) {
	stateDir, home := setupEnv(t)
	root := filepath.Join(home, "Pictures")
	writePNG(t, filepath.Join(root, "01.png"), 2, 2)
	for _, name := range []string{"Alpha", "alpine", "Beta", ".hidden", "many0", "many1", "many2", "many3", "many4", "many5", "many6"} {
		if err := os.MkdirAll(filepath.Join(root, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	sub := filepath.Join(root, "Sub")
	for _, name := range []string{"inner", ".hiddenChild"} {
		if err := os.MkdirAll(filepath.Join(sub, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeBytes(t, filepath.Join(sub, "File.txt"), []byte("x"))
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	// Symlinks: one inside roots, one outside.
	if err := os.Symlink(filepath.Join(root, "Alpha"), filepath.Join(sub, "LinkIn")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(sub, "OutLink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "LinkOut")); err != nil {
		t.Fatal(err)
	}

	// Pre-populate recent.json before New, including an outside-root entry.
	recentPath := filepath.Join(stateDir, "spixr", "recent.json")
	if err := os.MkdirAll(filepath.Dir(recentPath), 0o755); err != nil {
		t.Fatal(err)
	}
	recentPayload, _ := json.Marshal([]string{
		outside,
		filepath.Join(sub, "inner"),
		filepath.Join(root, "Beta"),
		filepath.Join(root, "Alpha"),
		filepath.Join(sub),
	})
	writeBytes(t, recentPath, recentPayload)

	cfg := testConfig(root)
	cfg.Web.Mode = "open"
	cfg.Web.Roots = []string{root}
	entries, err := scan.Scan(root, scan.Options{Sort: "natural"})
	if err != nil {
		t.Fatal(err)
	}
	s, err := New(Options{Config: cfg, RootDir: root, Entries: entries})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	defer s.Close()
	h := s.Handler()
	st := createSession(t, h, nil)
	sid := st.Session

	// Empty input returns recents filtered to allowed roots and existing dirs,
	// with the startup folder remembered first.
	for _, input := range []string{"", "   "} {
		got := suggestionsFor(t, h, sid, input, nil)
		// recent.Load caps at 4 before the startup folder is remembered; the
		// outside entry is then filtered from suggestions.
		want := []suggestionJSON{
			{Text: filepath.Clean(root), Label: "~/Pictures", Recent: true},
			{Text: filepath.Join(sub, "inner"), Label: "~/Pictures/Sub/inner", Recent: true},
			{Text: filepath.Join(root, "Beta"), Label: "~/Pictures/Beta", Recent: true},
		}
		if len(got) != len(want) {
			t.Fatalf("recent suggestions(%q) = %+v, want %+v", input, got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Errorf("recent[%d] = %+v, want %+v", i, got[i], want[i])
			}
		}
	}
	// recent.json was updated with startup folder at front.
	saved, err := os.ReadFile(recentPath)
	if err != nil {
		t.Fatalf("read recent.json: %v", err)
	}
	var savedList []string
	if err := json.Unmarshal(saved, &savedList); err != nil {
		t.Fatalf("recent.json decode: %v", err)
	}
	if len(savedList) == 0 || savedList[0] != filepath.Clean(root) {
		t.Errorf("recent.json = %v, want startup folder first", savedList)
	}

	// Case-sensitive name prefix completions.
	got := suggestionsFor(t, h, sid, "A", nil)
	if len(got) != 1 || got[0] != (suggestionJSON{Text: "Alpha/", Label: "Alpha/", Recent: false}) {
		t.Errorf("input A = %+v", got)
	}
	// Raw input is not trimmed.
	if got := suggestionsFor(t, h, sid, " Alpha", nil); len(got) != 0 {
		t.Errorf("raw input leading space = %+v", got)
	}
	// Hidden directories only when the typed prefix starts with ".".
	got = suggestionsFor(t, h, sid, ".", nil)
	if len(got) != 1 || got[0].Text != ".hidden/" || got[0].Label != ".hidden/" || got[0].Recent {
		t.Errorf("hidden completions = %+v", got)
	}
	got = suggestionsFor(t, h, sid, "Sub/", nil)
	want := []suggestionJSON{
		{Text: "Sub/LinkIn/", Label: "Sub/LinkIn/", Recent: false},
		{Text: "Sub/inner/", Label: "Sub/inner/", Recent: false},
	}
	if len(got) != len(want) {
		t.Fatalf("Sub/ suggestions = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Sub/[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
	got = suggestionsFor(t, h, sid, "Sub/.", nil)
	if len(got) != 1 || got[0].Text != "Sub/.hiddenChild/" {
		t.Errorf("Sub/. suggestions = %+v", got)
	}
	// Absolute prefix keeps absolute text/label.
	got = suggestionsFor(t, h, sid, filepath.Join(root, "Sub")+"/", nil)
	if len(got) != 2 || got[0].Text != filepath.Join(root, "Sub", "LinkIn")+"/" || got[0].Label != got[0].Text || got[1].Text != filepath.Join(root, "Sub", "inner")+"/" {
		t.Errorf("absolute suggestions = %+v", got)
	}
	// Tilde prefix keeps the tilde in text/label.
	got = suggestionsFor(t, h, sid, "~/Pictures/Sub/", nil)
	if len(got) != 2 || got[0].Text != "~/Pictures/Sub/LinkIn/" || got[0].Label != "~/Pictures/Sub/LinkIn/" || got[1].Text != "~/Pictures/Sub/inner/" {
		t.Errorf("tilde suggestions = %+v", got)
	}
	// Limit 5, sorted by ReadDir order.
	got = suggestionsFor(t, h, sid, "many", nil)
	if len(got) != 5 {
		t.Fatalf("many suggestions len = %d: %+v", len(got), got)
	}
	for i := 0; i < 5; i++ {
		wantText := fmt.Sprintf("many%d/", i)
		if got[i].Text != wantText || got[i].Label != wantText || got[i].Recent {
			t.Errorf("many[%d] = %+v, want %s", i, got[i], wantText)
		}
	}
	// Outside-root leakage is prevented.
	for _, input := range []string{"../", outside + "/", "LinkOut/", filepath.Join(root, "LinkOut") + "/", "Sub/OutLink/", "does-not-exist/"} {
		got := suggestionsFor(t, h, sid, input, nil)
		if len(got) != 0 {
			t.Errorf("input %q leaked suggestions: %+v", input, got)
		}
	}
	// Empty suggestions JSON is [] not null.
	rec := doReq(t, h, httptest.NewRequest(http.MethodGet, "/api/sessions/"+sid+"/suggestions?input=nothing/", nil), nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"suggestions":[]`) {
		t.Errorf("empty suggestions body = %d %q", rec.Code, rec.Body.String())
	}

	// Opening a folder records it as the most recent suggestion.
	opened := filepath.Join(root, "Sub")
	st = mustAct(t, h, sid, map[string]any{"action": "open", "value": opened}, nil)
	if st.Folder != opened {
		t.Fatalf("open Sub folder = %q", st.Folder)
	}
	got = suggestionsFor(t, h, sid, "", nil)
	if len(got) == 0 || got[0].Text != opened || got[0].Label != "~/Pictures/Sub" || !got[0].Recent {
		t.Errorf("recents after open = %+v", got)
	}
	if len(got) > maxRecentSuggestions {
		t.Errorf("recents count = %d > max %d", len(got), maxRecentSuggestions)
	}
	// Suggestions for missing session.
	rec = doReq(t, h, httptest.NewRequest(http.MethodGet, "/api/sessions/missing/suggestions?input=", nil), nil)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "session not found") {
		t.Errorf("missing session suggestions = %d %q", rec.Code, rec.Body.String())
	}
}
