package uiassets

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const (
	uiDir       = "../../ui"
	specPath    = "../../docs/functional-spec.md"
	budgetBytes = 360 * 1024
)

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return string(b)
}

func uiFiles(t *testing.T) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(uiDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(uiDir, p)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk ui: %v", err)
	}
	sort.Strings(files)
	return files
}

var refRe = regexp.MustCompile(`(?:href|src)="([^"]+)"`)

// Every file index.html references exists, and every file in ui/ is referenced (no dead files).
func TestBundleComplete(t *testing.T) {
	index := readFile(t, filepath.Join(uiDir, "index.html"))
	refs := map[string]bool{"index.html": true}
	for _, m := range refRe.FindAllStringSubmatch(index, -1) {
		refs[m[1]] = true
		if _, err := os.Stat(filepath.Join(uiDir, m[1])); err != nil {
			t.Errorf("index.html references missing file %s", m[1])
		}
	}
	for _, f := range uiFiles(t) {
		if !refs[f] {
			t.Errorf("ui/%s is not referenced by index.html", f)
		}
	}
}

// The interface never talks to the network: all I/O goes through the Bridge API.
func TestNoNetwork(t *testing.T) {
	forbidden := []string{"http://", "https://", "//cdn", "fetch(", "XMLHttpRequest", "new WebSocket", "@import", "sendBeacon", "EventSource"}
	for _, f := range uiFiles(t) {
		body := readFile(t, filepath.Join(uiDir, f))
		for _, bad := range forbidden {
			if strings.Contains(body, bad) {
				t.Errorf("ui/%s contains %q", f, bad)
			}
		}
	}
	index := readFile(t, filepath.Join(uiDir, "index.html"))
	if !strings.Contains(index, `http-equiv="Content-Security-Policy"`) || !strings.Contains(index, "connect-src 'none'") {
		t.Error("index.html must declare a CSP with connect-src 'none'")
	}
}

func TestSizeBudget(t *testing.T) {
	var total int64
	for _, f := range uiFiles(t) {
		st, err := os.Stat(filepath.Join(uiDir, f))
		if err != nil {
			t.Fatal(err)
		}
		total += st.Size()
	}
	if total > budgetBytes {
		t.Errorf("ui/ is %d bytes, budget %d", total, budgetBytes)
	}
}

var (
	quotedRe = regexp.MustCompile(`'([A-Za-z_.]+)'`)
	tickRe   = regexp.MustCompile("`([A-Za-z_.]+)`")
	callRe   = regexp.MustCompile(`\bB\.(?:call|set)\('([A-Za-z_.]+)'`)
)

// jsArray returns the quoted strings of `var NAME = [ ... ];` in bridge.js.
func jsArray(t *testing.T, src, name string) []string {
	t.Helper()
	start := strings.Index(src, "var "+name+" = [")
	if start < 0 {
		t.Fatalf("bridge.js: array %s not found", name)
	}
	end := strings.Index(src[start:], "];")
	var out []string
	for _, m := range quotedRe.FindAllStringSubmatch(src[start:start+end], -1) {
		out = append(out, m[1])
	}
	return out
}

// section returns the spec text between two headings (end may be empty for "to the next ### or ##").
func section(t *testing.T, spec, from string) string {
	t.Helper()
	i := strings.Index(spec, from)
	if i < 0 {
		t.Fatalf("spec: heading %q not found", from)
	}
	rest := spec[i+len(from):]
	if j := strings.Index(rest, "\n##"); j >= 0 {
		rest = rest[:j]
	}
	return rest
}

func specMethods(t *testing.T, spec string) []string {
	var out []string
	for _, line := range strings.Split(section(t, spec, "### Базовый перечень методов Bridge API"), "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cell := strings.SplitN(line[1:], "|", 2)[0]
		if m := tickRe.FindStringSubmatch(cell); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

func specEvents(t *testing.T, spec string) []string {
	var out []string
	for _, line := range strings.Split(section(t, spec, "### События ядра (`event`)"), "\n") {
		if m := regexp.MustCompile("^- `([a-zA-Z.]+)`").FindStringSubmatch(line); m != nil {
			out = append(out, m[1])
		}
	}
	return out
}

func specErrors(t *testing.T, spec string) []string {
	var out []string
	for _, m := range tickRe.FindAllStringSubmatch(section(t, spec, "### Стандартные коды ошибок"), -1) {
		out = append(out, m[1])
	}
	return out
}

func sameSet(t *testing.T, what string, ui, spec []string) {
	t.Helper()
	if len(ui) == 0 || len(spec) == 0 {
		t.Fatalf("%s: empty list (ui %d, spec %d)", what, len(ui), len(spec))
	}
	in := func(list []string) map[string]bool {
		m := map[string]bool{}
		for _, s := range list {
			m[s] = true
		}
		return m
	}
	u, s := in(ui), in(spec)
	for k := range u {
		if !s[k] {
			t.Errorf("%s: %s is in ui/js/bridge.js but not in docs/functional-spec.md", what, k)
		}
	}
	for k := range s {
		if !u[k] {
			t.Errorf("%s: %s is in docs/functional-spec.md but not in ui/js/bridge.js", what, k)
		}
	}
}

// The UI's Bridge client and the specification list the same methods, events and error codes,
// and the UI calls only declared methods.
func TestBridgeContract(t *testing.T) {
	bridge := readFile(t, filepath.Join(uiDir, "js/bridge.js"))
	spec := readFile(t, specPath)
	methods := jsArray(t, bridge, "METHODS")
	sameSet(t, "methods", methods, specMethods(t, spec))
	sameSet(t, "events", jsArray(t, bridge, "EVENTS"), specEvents(t, spec))
	sameSet(t, "error codes", jsArray(t, bridge, "ERROR_CODES"), specErrors(t, spec))

	declared := map[string]bool{}
	for _, m := range methods {
		declared[m] = true
	}
	for _, f := range uiFiles(t) {
		if !strings.HasSuffix(f, ".js") {
			continue
		}
		for _, m := range callRe.FindAllStringSubmatch(readFile(t, filepath.Join(uiDir, f)), -1) {
			if !declared[m[1]] {
				t.Errorf("ui/%s calls undeclared Bridge method %s", f, m[1])
			}
		}
	}
}

// Internal work markers never reach deliverables.
func TestNoInternalMarkers(t *testing.T) {
	marker := "[Выбор " + "агента]"
	check := func(path string) {
		if strings.Contains(readFile(t, path), marker) {
			t.Errorf("%s contains an internal marker", path)
		}
	}
	for _, f := range uiFiles(t) {
		check(filepath.Join(uiDir, f))
	}
	docs, _ := filepath.Glob("../../docs/*.md")
	for _, d := range docs {
		check(d)
	}
}

// Syntax check of every script when Node.js is available (skipped otherwise).
func TestScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	for _, f := range uiFiles(t) {
		if !strings.HasSuffix(f, ".js") {
			continue
		}
		out, err := exec.Command(node, "--check", filepath.Join(uiDir, f)).CombinedOutput()
		if err != nil {
			t.Errorf("ui/%s: %v\n%s", f, err, out)
		}
	}
}

var (
	keyUseRe = regexp.MustCompile(`\bt\('([a-zA-Z0-9_.]+)'`)
	keyDefRe = regexp.MustCompile(`(?m)^\s*'([a-zA-Z0-9_.]+)':`)
	cyrRe    = regexp.MustCompile(`[А-Яа-яЁё]`)
)

// Interface text lives only in the locale dictionaries: screens use keys that exist in the Russian
// (default) dictionary, every error code has a message, and no Cyrillic is hard-coded elsewhere.
// The simulator is exempt: it stands in for the core, whose catalog names arrive localized.
func TestLocaleDictionary(t *testing.T) {
	ru := readFile(t, filepath.Join(uiDir, "js/locales/ru.js"))
	defined := map[string]bool{}
	for _, m := range keyDefRe.FindAllStringSubmatch(ru, -1) {
		defined[m[1]] = true
	}
	if len(defined) == 0 {
		t.Fatal("ru.js defines no keys")
	}
	for _, f := range uiFiles(t) {
		if !strings.HasSuffix(f, ".js") || strings.HasPrefix(f, "js/locales/") {
			continue
		}
		body := readFile(t, filepath.Join(uiDir, f))
		for _, m := range keyUseRe.FindAllStringSubmatch(body, -1) {
			key := m[1]
			if strings.HasSuffix(key, ".") || strings.HasSuffix(key, "_") {
				continue // dynamic key, checked below
			}
			if !defined[key] && !definedPrefix(defined, key) {
				t.Errorf("ui/%s uses key %q missing in ru.js", f, key)
			}
		}
		if f != "js/sim.js" {
			for i, line := range strings.Split(body, "\n") {
				if cyrRe.MatchString(line) {
					t.Errorf("ui/%s:%d hard-codes interface text; move it to js/locales/ru.js", f, i+1)
				}
			}
		}
	}
	for _, code := range jsArray(t, readFile(t, filepath.Join(uiDir, "js/bridge.js")), "ERROR_CODES") {
		if !defined["err."+code] {
			t.Errorf("ru.js has no message err.%s", code)
		}
	}
}

// definedPrefix accepts keys concatenated with a suffix at run time (e.g. 'wiz.color' + c).
func definedPrefix(defined map[string]bool, key string) bool {
	for k := range defined {
		if strings.HasPrefix(k, key) && len(k) > len(key) {
			return true
		}
	}
	return false
}

// The repository is prepared for publication: no internal tracker references, private domains
// or third-party vendor APK package/library identifiers in code, interface or documentation.
func TestPublicClean(t *testing.T) {
	bad := regexp.MustCompile(`\bH` + `#\d+|\bask` + `_\d+|\bdec` + `_\d+|\bGRL` + `-\d+|czn` + `cpb|cf` + `-shot|com\.zeng` + `ge\.|com\.sple` + `d\.|com\.lenze` + `tech\.|com\.example\.blelib` + `rary\.`)
	root := "../.."
	err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(p) {
		case ".go", ".md", ".js", ".css", ".html", ".json", ".mod", ".java", ".xml", ".sh", ".c", ".h", ".yml", ".yaml":
		default:
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if loc := bad.FindIndex(b); loc != nil {
			t.Errorf("%s contains a non-public reference %q", p, b[loc[0]:loc[1]])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// build-apk.sh must fail closed when no signing key is supplied, never silently
// generating a throwaway random keystore unless ALLOW_EPHEMERAL_DEBUG_KEY=1 is set.
func TestBuildApkScriptRefusesSilentEphemeralKey(t *testing.T) {
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not installed")
	}
	script := "../../scripts/build-apk.sh"

	if out, err := exec.Command(bash, "-n", script).CombinedOutput(); err != nil {
		t.Fatalf("bash -n %s failed: %v\n%s", script, err, out)
	}

	runWithEnv := func(extra []string) (string, error) {
		cmd := exec.Command(bash, script)
		cmd.Env = append([]string{
			"PATH=" + os.Getenv("PATH"),
			"ANDROID_SDK_ROOT=" + filepath.Join(t.TempDir(), "missing-sdk"),
		}, extra...)
		b, err := cmd.CombinedOutput()
		return string(b), err
	}

	// 1. No signing credentials at all -> must fail with signing error (not SDK error).
	out, err := runWithEnv(nil)
	if err == nil {
		t.Fatalf("expected build-apk.sh without signing credentials to fail, output:\n%s", out)
	}
	if !strings.Contains(out, "SIGNING_KEY_PK8") || !strings.Contains(out, "ALLOW_EPHEMERAL_DEBUG_KEY=1") {
		t.Fatalf("expected clear signing credentials error, got:\n%s", out)
	}

	// 2. Partial PK8 config (missing cert) -> must fail.
	out, err = runWithEnv([]string{"SIGNING_KEY_PK8=/nonexistent/key.pk8"})
	if err == nil || !strings.Contains(out, "SIGNING_CERT_PEM") {
		t.Fatalf("expected partial PK8 config error, err=%v out:\n%s", err, out)
	}

	// 3. Non-existent KEYSTORE_PATH -> must fail.
	out, err = runWithEnv([]string{"KEYSTORE_PATH=/nonexistent/release.keystore", "KEY_PASS=test"})
	if err == nil || !strings.Contains(out, "KEYSTORE_PATH") {
		t.Fatalf("expected missing KEYSTORE_PATH error, err=%v out:\n%s", err, out)
	}

	// 4. Explicit ALLOW_EPHEMERAL_DEBUG_KEY=1 -> passes signing check and fails on missing SDK.
	out, err = runWithEnv([]string{"ALLOW_EPHEMERAL_DEBUG_KEY=1"})
	if err == nil || !strings.Contains(out, "Android toolchain path missing") {
		t.Fatalf("expected ALLOW_EPHEMERAL_DEBUG_KEY=1 to pass signing check and hit SDK check, err=%v out:\n%s", err, out)
	}
}
