// Package main holds the locales-update tool.
package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"busypeople.tech/server/internal/pkg/i18n"
)

// sourceFilter is the msgfilter filter of the source locale's catalog: it
// prints a translation back only when it differs from its source text. The
// trailing `x` keeps the translation's trailing newlines through `$(...)`.
const sourceFilter = `s=$(cat; printf x); s=${s%x}
src=$MSGFILTER_MSGID
if [ "${MSGFILTER_PLURAL_FORM:-0}" != 0 ]; then src=$MSGFILTER_MSGID_PLURAL; fi
[ "$s" = "$src" ] || printf %s "$s"`

func main() {
	if len(os.Args) < 2 {
		fmt.Println("Usage: go tool locales-update locale_directory")
		os.Exit(1)
	}
	poFiles, err := getPOTList(os.Args[1])
	if err != nil {
		fmt.Printf("Failed to get POT files list: %v\n", err)
		os.Exit(1)
	}
	if err = updatePOs(poFiles, os.Args[1]); err != nil {
		fmt.Printf("Failed to update PO files list: %v\n", err)
		os.Exit(1)
	}
}

func getPOTList(localeDir string) (map[string]string, error) {
	potFiles := make(map[string]string)
	files, readErr := os.ReadDir(localeDir)
	if readErr != nil {
		return nil, fmt.Errorf("failed to read %s: %w", localeDir, readErr)
	}
	fToClose := make([]io.Closer, 0)
	defer func(fToClose *[]io.Closer) {
		for _, f := range *fToClose {
			_ = f.Close()
		}
	}(&fToClose)
	for _, file := range files {
		if !strings.HasSuffix(file.Name(), ".pot") {
			continue
		}
		path := filepath.Join(localeDir, file.Name())
		f, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("failed to open %s: %w", file.Name(), err)
		}
		fToClose = append(fToClose, f)
		po, err := i18n.ParsePOFile(f)
		if err != nil {
			return nil, fmt.Errorf("failed to parse %s: %w", file.Name(), err)
		}
		v, ok := po.Header.Get("X-BusyPeople-Domain")
		if !ok || len(v.GetValues()) == 0 {
			return nil, fmt.Errorf("%s: file has no X-BusyPeople-Domain", file.Name())
		}
		domain := v.GetValues()[0]
		potFiles[domain] = path
	}

	return potFiles, nil
}

func updatePOs(potFiles map[string]string, localeDir string) error {
	for _, loc := range i18n.All() {
		dir := path.Join(localeDir, string(loc.Code()))
		if err := os.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("failed to create locale directory %s: %w", dir, err)
		}
		for domain, pot := range potFiles {
			fileName, err := i18n.GetPOFileForDomain(domain)
			if err != nil {
				return fmt.Errorf("failed to get PO file for domain %s: %w", domain, err)
			}
			file := filepath.Join(dir, fileName)
			st, err := os.Stat(file)
			var errGenerate error

			switch {
			case errors.Is(err, os.ErrNotExist):
				errGenerate = msgInit(pot, file, string(loc.Code()))
			case err != nil:
				return fmt.Errorf("failed to stat %s: %w", file, err)
			case st.IsDir():
				return fmt.Errorf("%s is a directory, not a file", file)
			default:
				errGenerate = msgMerge(pot, file)
			}

			if errGenerate != nil {
				return fmt.Errorf("failed to generate: %s: %w", file, errGenerate)
			}
			if err = cleanPO(file, loc.Code() == i18n.DefaultLocale.Code()); err != nil {
				return fmt.Errorf("failed to clean: %s: %w", file, err)
			}
		}
	}
	return nil
}

func msgMerge(pot, po string) error {
	msgmerge, err := exec.LookPath("msgmerge")
	if err != nil {
		return fmt.Errorf("failed to get msgmerge path: %w", err)
	}
	//nolint:noctx // It's ok in a tool
	out, err := exec.Command(msgmerge, "-U", "-N", po, pot).Output()
	if err != nil {
		return fmt.Errorf("failed to run msgmerge: %w: %s", err, out)
	}
	return nil
}

func msgInit(pot, po, locale string) error {
	msginit, err := exec.LookPath("msginit")
	if err != nil {
		return fmt.Errorf("failed to get msginit path: %w", err)
	}
	//nolint:noctx // It's ok in a tool
	out, err := exec.Command(
		msginit,
		"--no-translator",
		"-l", locale,
		"-o", po,
		"-i", pot,
	).Output()
	if err != nil {
		return fmt.Errorf("failed to run msginit: %w: %s", err, out)
	}
	return nil
}

// cleanPO cleans a catalog after a merge or a creation. msgmerge still
// marks some entries fuzzy (a text turned plural, for example), and gettext
// would serve them as translations: they are emptied, to be translated for
// real. In the source locale's catalog, translations identical to the
// source text are emptied too: msginit fills it with the source texts,
// which would then hide later source changes. Those that differ are kept,
// as deliberate overrides.
func cleanPO(po string, source bool) error {
	if err := msgAttrib(po); err != nil {
		return err
	}
	if !source {
		return nil
	}
	return msgFilter(po)
}

// msgAttrib empties the fuzzy entries of a catalog and clears their flag.
func msgAttrib(po string) error {
	msgattrib, err := exec.LookPath("msgattrib")
	if err != nil {
		return fmt.Errorf("failed to get msgattrib path: %w", err)
	}
	//nolint:noctx // It's ok in a tool
	out, err := exec.Command(msgattrib, "--clear-fuzzy", "--empty", "--output-file="+po, po).CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to run msgattrib: %w: %s", err, out)
	}
	return nil
}

// msgFilter empties the translations of a catalog that are identical to
// their source text (msgid, or msgid_plural for the plural forms), keeping
// its header. The filter reads the whole translation, trailing newlines
// included, and prints it back only when it differs.
func msgFilter(po string) error {
	msgfilter, err := exec.LookPath("msgfilter")
	if err != nil {
		return fmt.Errorf("failed to get msgfilter path: %w", err)
	}
	//nolint:noctx // It's ok in a tool
	out, err := exec.Command(
		msgfilter,
		"--keep-header",
		"--input="+po,
		"--output-file="+po,
		"sh", "-c", sourceFilter,
	).CombinedOutput()
	if err != nil {
		return fmt.Errorf("failed to run msgfilter: %w: %s", err, out)
	}
	return nil
}
