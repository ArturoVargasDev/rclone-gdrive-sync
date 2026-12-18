package trash

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/ArturoVargasDev/rclone-gdrive-sync/internal/i18n"
)

var datePrefixRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}/.+$`)

// List returns sorted relative paths (YYYY-MM-DD/...) of regular files in trashBase.
func List(trashBase string) ([]string, error) {
	if _, err := os.Stat(trashBase); err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var items []string
	err := filepath.WalkDir(trashBase, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		if d.IsDir() || d.Type()&os.ModeSymlink != 0 || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(trashBase, p)
		if err != nil {
			return err
		}
		items = append(items, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(items)
	return items, nil
}

// Restore moves relPath (YYYY-MM-DD/path/to/file) from trashBase into localDir.
// It rejects path traversal, symlinks, and overwriting existing files unless force is true.
func Restore(trashBase, localDir, relPath string, force bool) (string, error) {
	if relPath == "" {
		return "", errors.New(i18n.T("indica la ruta a restaurar (ver 'gdrive-sync trash list')", "specify the path to restore (see 'gdrive-sync trash list')"))
	}
	if strings.HasPrefix(relPath, "/") ||
		strings.Contains("/"+relPath+"/", "/../") ||
		strings.Contains("/"+relPath+"/", "/./") ||
		strings.Contains(relPath, "//") {
		return "", errors.New(i18n.T("ruta inválida (no se permiten rutas absolutas, '.', '..' ni '//')", "invalid path (absolute paths, '.', '..', and '//' are not allowed)"))
	}
	if !datePrefixRe.MatchString(relPath) {
		return "", errors.New(i18n.T("formato esperado AAAA-MM-DD/ruta/al/archivo", "expected format YYYY-MM-DD/path/to/file"))
	}

	src := filepath.Join(trashBase, filepath.FromSlash(relPath))
	info, err := os.Lstat(src)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New(i18n.T("no existe en la papelera: ", "not found in trash: ") + relPath)
	}

	idx := strings.IndexByte(relPath, '/')
	destRel := relPath[idx+1:]
	dest := filepath.Join(localDir, filepath.FromSlash(destRel))

	cleanBase := filepath.Clean(localDir)
	relCheck, err := filepath.Rel(cleanBase, dest)
	if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", errors.New(i18n.T("ruta destino fuera de LOCAL_DIR", "destination path escapes LOCAL_DIR"))
	}

	if _, err := os.Lstat(dest); err == nil && !force {
		return "", errors.New(i18n.T("ya existe "+dest+". Usa --force para sobreescribirlo", dest+" already exists. Use --force to overwrite"))
	}

	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return "", err
	}
	if err := moveFile(src, dest); err != nil {
		return "", err
	}
	return dest, nil
}

func moveFile(src, dst string) error {
	if err := os.Rename(src, dst); err == nil {
		return nil
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()

	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Remove(src)
}
