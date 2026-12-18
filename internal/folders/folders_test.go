package folders

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/rclone"
)

type fakeRunner struct {
	dirs  []string
	calls [][]string
}

func (f *fakeRunner) LookPath() (string, error) { return "/usr/bin/rclone", nil }
func (f *fakeRunner) RunStream(context.Context, []string, func(rclone.LogEvent)) error {
	return nil
}
func (f *fakeRunner) RunInteractive(context.Context, []string, io.Reader, io.Writer, io.Writer) error {
	return nil
}
func (f *fakeRunner) Run(_ context.Context, args []string) (string, string, error) {
	f.calls = append(f.calls, args)
	switch args[0] {
	case "lsf":
		var b strings.Builder
		for _, d := range f.dirs {
			b.WriteString(d + "/\n")
		}
		return b.String(), "", nil
	case "mkdir":
		name := strings.TrimPrefix(args[1], "gdrive:")
		f.dirs = append(f.dirs, name)
		return "", "", nil
	}
	return "", "", nil
}

func TestListAndCreateRemote(t *testing.T) {
	fr := &fakeRunner{dirs: []string{"Videos", "Documentos"}}
	dirs, err := ListRemote(context.Background(), fr, "gdrive:")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(dirs, []string{"Documentos", "Videos"}) {
		t.Fatalf("unexpected dirs: %v", dirs)
	}

	for _, bad := range []string{"", " ", "..", "a/b", "RCLONE_TEST"} {
		if _, err := CreateRemote(context.Background(), fr, "gdrive:", bad); err == nil {
			t.Fatalf("expected invalid folder name %q to fail", bad)
		}
	}

	created, err := CreateRemote(context.Background(), fr, "gdrive:", "  Proyectos ")
	if err != nil || created != "Proyectos" {
		t.Fatalf("CreateRemote failed: %q err=%v", created, err)
	}
	if len(fr.calls) < 2 || fr.calls[1][0] != "mkdir" || fr.calls[1][1] != "gdrive:Proyectos" {
		t.Fatalf("expected mkdir gdrive:Proyectos, got %v", fr.calls)
	}
}

func TestSelectionOrderAndRoundTrip(t *testing.T) {
	fp := filepath.Join(t.TempDir(), "filter.txt")
	initial := "- **/node_modules/**\n- **/.git/**\n"
	if err := os.WriteFile(fp, []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := WriteSelection(fp, true, []string{"Proyectos", "Documentos", "Proyectos"}); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(fp)
	txt := string(data)

	idxSentinel := strings.Index(txt, "+ /RCLONE_TEST")
	idxExcl := strings.Index(txt, "- **/node_modules/**")
	idxInc := strings.Index(txt, "+ /Documentos/**")
	idxWild := strings.Index(txt, "\n- *\n")
	if idxSentinel < 0 || idxExcl < idxSentinel || idxInc < idxExcl || idxWild < idxInc {
		t.Fatalf("invalid rule order in filter.txt:\n%s", txt)
	}

	sel, items, err := ReadSelection(fp)
	if err != nil || !sel || !slices.Equal(items, []string{"Documentos", "Proyectos"}) {
		t.Fatalf("ReadSelection mismatch: sel=%v items=%v err=%v", sel, items, err)
	}

	// Switch back to full "My Drive" mode
	if err := WriteSelection(fp, false, nil); err != nil {
		t.Fatal(err)
	}
	sel2, items2, err := ReadSelection(fp)
	if err != nil || sel2 || len(items2) != 0 {
		t.Fatalf("expected selective=false, got sel=%v items=%v err=%v", sel2, items2, err)
	}
	data2, _ := os.ReadFile(fp)
	if strings.Contains(string(data2), "+ /RCLONE_TEST") || strings.Contains(string(data2), "\n- *\n") {
		t.Fatalf("expected managed rules to be removed:\n%s", string(data2))
	}
	if !strings.Contains(string(data2), "- **/node_modules/**") {
		t.Fatalf("expected user exclusions to be preserved:\n%s", string(data2))
	}
}
