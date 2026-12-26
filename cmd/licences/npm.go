package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/sync/errgroup"

	"busypeople.tech/server/internal/pkg/licences"
)

const (
	npmRegistry = "https://registry.npmjs.org/"
	// maxDownload is far above the size of any package read here.
	maxDownload = 64 << 20
	npmTimeout  = 5 * time.Minute
	// npmDownloads is how many packages are downloaded at once.
	npmDownloads = 8
)

var (
	// bundleSize is a line of the log of what a bundle includes, written by
	// Swagger UI's build. The source maps published with it cannot be used:
	// those of 5.36.0 are of an older build.
	bundleSize = regexp.MustCompile(`(?m)^(\S+): [\d.]+ K?B \(`)
	// styles are the packages the stylesheet includes, which that log does
	// not tell, named with their version in the comments of its source map.
	styles = regexp.MustCompile(`/\*! (normalize\.css|tailwindcss) v([\d.]+) \|`)
)

// UpdateSwaggerPackages records in thirdparty/swagger-packages.json the
// packages the bundles of a Swagger UI release include (dist: the extracted
// swagger-ui-dist package), in the versions its lock file tells, with their
// licence texts. A package without one is recorded without: the check then
// asks for it in the reviewed list.
func UpdateSwaggerPackages(ctx context.Context, root, dist string) error {
	ctx, cancel := context.WithTimeout(ctx, npmTimeout)
	defer cancel()
	version, err := readText(root, swaggerDir, "VERSION")
	if err != nil {
		return err
	}
	version = strings.TrimSpace(version)
	bundled, err := bundledPackages(ctx, dist, version)
	if err != nil {
		return err
	}
	out := SwaggerPackages{Version: version, Packages: make([]licences.Licence, len(bundled))}
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(npmDownloads)
	for n, p := range bundled {
		group.Go(func() error {
			l, errPackage := npmLicence(ctx, p[0], p[1])
			if errPackage != nil {
				return fmt.Errorf("%s@%s: %w", p[0], p[1], errPackage)
			}
			out.Packages[n] = l
			return nil
		})
	}
	if err = group.Wait(); err != nil {
		return err
	}
	licences.Sort(out.Packages)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err = enc.Encode(out); err != nil {
		return fmt.Errorf("failed to encode the packages: %w", err)
	}
	//nolint:gosec // A file to commit, read by everyone.
	return os.WriteFile(filepath.Join(root, swaggerPackagesFile), buf.Bytes(), 0o644)
}

// alsoBundled are packages included in the bundles or the stylesheet that
// neither tells: tachyons in the stylesheet, and regenerator-runtime (in
// *.LICENSE.txt) inside @babel/runtime.
func alsoBundled() []string { return []string{"tachyons-sass", "regenerator-runtime"} }

// npmPackage is a version of an npm package, as the registry describes it.
type npmPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// License is a string, but an object in old packages.
	License json.RawMessage `json:"license"`
	Dist    struct {
		Tarball   string `json:"tarball"`
		Integrity string `json:"integrity"`
	} `json:"dist"`
}

// bundledPackages are the names and versions of the packages in a release.
func bundledPackages(ctx context.Context, dist, version string) ([][2]string, error) {
	sizes, err := readText(dist, "log.bundle-sizes.swagger-ui.txt")
	if err != nil {
		return nil, err
	}
	css, err := readText(dist, "swagger-ui.css.map")
	if err != nil {
		return nil, err
	}
	raw, err := download(ctx, "https://raw.githubusercontent.com/swagger-api/swagger-ui/v"+version+"/package-lock.json")
	if err != nil {
		return nil, err
	}
	var lock struct {
		Packages map[string]struct {
			Version string `json:"version"`
		} `json:"packages"`
	}
	if err = json.Unmarshal(raw, &lock); err != nil {
		return nil, fmt.Errorf("failed to read the lock file of Swagger UI: %w", err)
	}

	names := alsoBundled()
	for _, m := range bundleSize.FindAllStringSubmatch(sizes, -1) {
		if m[1] != "<self>" {
			names = appendNew(names, []string{m[1]})
		}
	}
	found := styles.FindAllStringSubmatch(css, -1)
	if len(names) == len(alsoBundled()) || len(found) == 0 {
		return nil, errors.New("the release no longer tells what its bundles include: check its files")
	}
	out := make([][2]string, 0, len(names)+len(found))
	for _, name := range names {
		p, ok := lock.Packages["node_modules/"+name]
		if !ok {
			return nil, fmt.Errorf("%s is bundled, but not in the lock file of Swagger UI", name)
		}
		out = append(out, [2]string{name, p.Version})
	}
	for _, m := range found {
		if p := [2]string{m[1], m[2]}; !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out, nil
}

// npmLicence reads the licence and notice of a version of an npm package.
func npmLicence(ctx context.Context, name, version string) (licences.Licence, error) {
	raw, err := download(ctx, npmRegistry+name+"/"+version)
	if err != nil {
		return licences.Licence{}, err
	}
	var p npmPackage
	if err = json.Unmarshal(raw, &p); err != nil {
		return licences.Licence{}, fmt.Errorf("failed to read the package: %w", err)
	}
	out := licences.Licence{Name: name, Version: version, Source: npmSource(name, version)}
	var licence string
	if json.Unmarshal(p.License, &licence) == nil {
		out.Licence = strings.Trim(licence, "()")
	}
	if raw, err = download(ctx, p.Dist.Tarball); err != nil {
		return licences.Licence{}, err
	}
	sum := sha512.Sum512(raw)
	if want := "sha512-" + base64.StdEncoding.EncodeToString(sum[:]); p.Dist.Integrity != want {
		return licences.Licence{}, errors.New("the package does not match its published integrity")
	}
	out.Text, err = tarballLicence(raw)
	return out, err
}

// tarballLicence joins the licences, then the notices, at the root of an
// npm package; empty without any.
func tarballLicence(tarball []byte) (string, error) {
	zr, err := gzip.NewReader(bytes.NewReader(tarball))
	if err != nil {
		return "", fmt.Errorf("failed to read the package: %w", err)
	}
	texts := map[string]string{}
	for tr := tar.NewReader(zr); ; {
		h, errNext := tr.Next()
		if errors.Is(errNext, io.EOF) {
			break
		}
		if errNext != nil {
			return "", fmt.Errorf("failed to read the package: %w", errNext)
		}
		name := path.Base(h.Name)
		if h.Typeflag != tar.TypeReg || strings.Count(path.Clean(h.Name), "/") != 1 || path.Ext(name) == ".js" ||
			(!licenceFile.MatchString(name) && !noticeFile.MatchString(name)) {
			continue
		}
		text, errRead := io.ReadAll(io.LimitReader(tr, maxDownload))
		if errRead != nil {
			return "", fmt.Errorf("failed to read the package: %w", errRead)
		}
		texts[name] = clean(string(text))
	}
	names := make([]string, 0, len(texts))
	for name := range texts {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		if na, nb := noticeFile.MatchString(a), noticeFile.MatchString(b); na != nb {
			if na {
				return 1
			}
			return -1
		}
		return strings.Compare(a, b)
	})
	if len(names) == 1 {
		return texts[names[0]], nil
	}
	parts := make([]string, 0, len(names))
	for _, name := range names {
		parts = append(parts, "==== "+name+" ====\n\n"+texts[name])
	}
	return strings.Join(parts, "\n"), nil
}

func npmSource(name, version string) string {
	return "https://www.npmjs.com/package/" + name + "/v/" + version
}

func download(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", url, err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("failed to download %s: %s", url, resp.Status)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxDownload))
	if err != nil {
		return nil, fmt.Errorf("failed to download %s: %w", url, err)
	}
	return raw, nil
}
