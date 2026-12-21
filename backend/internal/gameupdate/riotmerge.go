package gameupdate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Since gamemaster 0.1.35 the Riot games can be split into packages, one Hub game per product
// family (research/tach-riot-plan.md): "Lien Minh Huyen Thoai" holds LoL + TFT and a copy of the
// Riot Client, "VALORANT" holds VALORANT and another copy. Each package carries the snapshot of its
// own products only. The VNET client copies ONE source into C:\ProgramData\Riot Games, so a cafe
// that has several packages merges their snapshots into one folder on the game disk and sends that
// folder as riot_metadata_source (core: GameService.RiotMetadataSource).

// RiotSnapshot is one Riot package as the cafe server sees it.
type RiotSnapshot struct {
	// Dir is the server's path of <game>\_vnet\ProgramData\Riot Games.
	Dir string
	// WorkstationDir is the game folder as workstations see it (E:\Games\VALORANT): the master's
	// folder in the snapshot's text files becomes this, as the client would rewrite it.
	WorkstationDir string
}

// MergeRiotSnapshots writes the merge of srcs into dst, the server's path of
// <X>\_vnet\ProgramData\Riot Games with X a folder under root that holds nothing else. Files are
// written already rewritten for workstations and X has no master_game_dir.txt, so the client
// copies them as they are. Every Metadata\<folder> and every file outside Metadata comes from the
// first src that has it: srcs go in the order the cafe prefers (Hub priority), and each product
// sits in one package only once the split is done. Only files whose bytes change are written (a
// temp file, then a rename), files no src provides are deleted, and a link anywhere in dst's path is
// refused. It returns how many files it wrote plus deleted.
//
// A src whose record is broken, or whose snapshot is a link, fails the whole merge: the client
// would refuse it too, and a merge without it would drop a product.
func MergeRiotSnapshots(root, dst string, srcs []RiotSnapshot) (int, error) {
	type file struct {
		path string // source file
		from string // master's game folder (backslash form), "" for no rewrite
		to   string
	}
	if err := plainDirChain(root, dst); err != nil {
		return 0, err
	}
	want := map[string]string{} // relLower → rel as found
	files := map[string]file{}
	owner := map[string]int{} // unit → index of the src that provides it
	var total int64
	for i, s := range srcs {
		st, err := os.Lstat(s.Dir)
		if err != nil || !st.IsDir() || st.Mode()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return 0, fmt.Errorf("bản chụp Riot %s không phải thư mục thường", s.Dir)
		}
		from, err := snapshotMasterDir(s.Dir)
		if err != nil {
			return 0, err
		}
		to := strings.TrimRight(strings.ReplaceAll(s.WorkstationDir, "/", `\`), `\`)
		if strings.EqualFold(from, to) {
			from = ""
		}
		err = filepath.WalkDir(s.Dir, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(s.Dir, p)
			if err != nil || rel == "." {
				return err
			}
			if snapshotSkipped(rel, d.IsDir()) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() || !d.Type().IsRegular() {
				return nil // links are never followed
			}
			unit := mergeUnit(rel)
			if j, ok := owner[unit]; ok && j != i {
				return nil // an earlier package provides it
			}
			owner[unit] = i
			fi, err := d.Info()
			if err != nil {
				return err
			}
			total += fi.Size()
			key := strings.ToLower(filepath.ToSlash(rel))
			if _, dup := files[key]; !dup {
				want[key] = rel
				files[key] = file{p, from, to}
			}
			if len(files) > maxSnapshotFiles || total > maxSnapshotBytes {
				return errSnapshotTooBig
			}
			return nil
		})
		if err != nil {
			return 0, fmt.Errorf("đọc bản chụp Riot %s: %w", s.Dir, err)
		}
	}

	// Delete first, as CaptureRiot does: a stale file where a src now has a folder would block it.
	n := 0
	err := filepath.WalkDir(dst, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			if p == dst && errors.Is(walkErr, fs.ErrNotExist) {
				return nil
			}
			return walkErr
		}
		rel, err := filepath.Rel(dst, p)
		if err != nil || rel == "." || d.IsDir() {
			return err
		}
		if _, ok := files[strings.ToLower(filepath.ToSlash(rel))]; ok && d.Type().IsRegular() {
			return nil
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		n++
		return nil
	})
	if err != nil {
		return n, fmt.Errorf("dọn %s: %w", dst, err)
	}
	for key, f := range files {
		data, err := os.ReadFile(f.path)
		if err != nil {
			return n, err
		}
		rel := want[key]
		if f.from != "" && riotTextFile(rel) && len(data) <= maxRewriteBytes {
			data = rewriteRiotPaths(data, f.from, f.to)
		}
		target := filepath.Join(dst, rel)
		if sameFile(target, data) {
			continue
		}
		if err := writeSnapshotFile(root, target, data); err != nil {
			return n, fmt.Errorf("ghi %s: %w", target, err)
		}
		n++
	}
	return n, nil
}

// mergeUnit: what one package provides as a whole, "metadata/<folder>" for a file under
// Metadata\<folder>\, the file itself otherwise.
func mergeUnit(rel string) string {
	parts := strings.Split(strings.ToLower(filepath.ToSlash(rel)), "/")
	if len(parts) >= 3 && parts[0] == "metadata" {
		return parts[0] + "/" + parts[1]
	}
	return strings.Join(parts, "/")
}

// snapshotMasterDir reads <game>\_vnet\master_game_dir.txt next to the snapshot dir, with the
// client's rules (riotRewriteFor): no record is no rewrite, a broken one is an error.
func snapshotMasterDir(dir string) (string, error) {
	rec := filepath.Join(filepath.Dir(filepath.Dir(dir)), MasterDirRecord)
	st, err := os.Lstat(rec)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	var data []byte
	switch {
	case err != nil:
	case !st.Mode().IsRegular():
		err = errors.New("không phải tệp thường")
	case st.Size() > 1024:
		err = errors.New("dài quá 1024 byte")
	default:
		data, err = os.ReadFile(rec)
	}
	from := strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(string(data)), "/", `\`), `\`)
	if err == nil && (len(from) < 3 || from[1] != ':' || len(strings.FieldsFunc(from, func(r rune) bool { return r == '\\' })) < 2) {
		err = errors.New(`không phải thư mục trên ổ đĩa (ví dụ D:\VALORANT)`)
	}
	if err != nil {
		return "", fmt.Errorf("bản ghi đường dẫn master %s không hợp lệ: %v", rec, err)
	}
	return from, nil
}
