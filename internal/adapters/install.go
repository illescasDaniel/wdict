package adapters

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gofrs/flock"
	stardict "github.com/ianlewis/go-stardict"
	"github.com/illescasDaniel/wdict/internal/core"
	"github.com/klauspost/compress/zstd"
)

const dictionaryURL = "https://github.com/xxyzz/wiktionary_stardict/releases/download/20261018/en-en.tar.zst"
const dictionarySHA = "db0a650d0b707c82c6f495e8f9b6e122f9c4e10cb5551322591e35921e8b4765"
const dictionarySize int64 = 142487509
const dictionaryVersion = "20261018"
const dictionaryID = "wiktionary-en-20261018"

var FrenchDictionarySourceInfo = core.Source{ID: "wiktionary-fr-20261018", Name: "Wiktionnaire Français-Français", URL: "https://fr.wiktionary.org/", Attribution: "Wiktionary contributors, CC BY-SA 4.0; compiled by xxyzz; adapted by wdict", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/", AdditionalURLs: []string{"https://xxyzz.github.io/wiktionary_stardict/"}}

var SpanishDictionarySourceInfo = core.Source{ID: "wiktionary-es-20261018", Name: "Wikcionario Español-Español", URL: "https://es.wiktionary.org/", Attribution: "Wiktionary contributors, CC BY-SA 4.0; compiled by xxyzz; adapted by wdict", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/", AdditionalURLs: []string{"https://xxyzz.github.io/wiktionary_stardict/"}}
var GermanDictionarySourceInfo = core.Source{ID: "wiktionary-de-20261018", Name: "Wiktionary Deutsch-Deutsch", URL: "https://de.wiktionary.org/", Attribution: "Wiktionary contributors, CC BY-SA 4.0; compiled by xxyzz; adapted by wdict", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/", AdditionalURLs: []string{"https://xxyzz.github.io/wiktionary_stardict/"}}
var DictionarySourceInfo = core.Source{ID: dictionaryID, Name: "Wiktionary English-English", URL: "https://en.wiktionary.org/", Attribution: "Wiktionary contributors, CC BY-SA 4.0; compiled by xxyzz; adapted by wdict", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/", AdditionalURLs: []string{"https://xxyzz.github.io/wiktionary_stardict/"}}

type Installer struct {
	Dir             string
	Client          *http.Client
	mu              sync.Mutex
	packageOverride *packageMetadata // injected only by package tests
	Language        core.Language
}

type packageMetadata struct {
	URL, SHA string
	Size     int64
}

// languagePackage describes one installable dictionary language: its StarDict
// names, download pin, display name, validation sample and source metadata.
type languagePackage struct {
	base, version, id string
	name              string
	metadata          packageMetadata
	sample            string
	source            core.Source
}

// languagePackages is the descriptor table for every installable language.
// English is the fallback for an unset or unknown Installer.Language.
var languagePackages = map[core.Language]languagePackage{
	core.English: {
		base: "en-en", version: dictionaryVersion, id: dictionaryID,
		name:     "Wiktionary English-English",
		metadata: packageMetadata{URL: dictionaryURL, SHA: dictionarySHA, Size: dictionarySize},
		sample:   "hello",
		source:   DictionarySourceInfo,
	},
	core.Spanish: {
		base: "es-es", version: "es-20261018", id: "wiktionary-es-20261018",
		name:     "Wiktionary Spanish-Spanish",
		metadata: packageMetadata{URL: "https://github.com/xxyzz/wiktionary_stardict/releases/download/20261018/es-es.tar.zst", SHA: "0319285758d5d40022c3cc00c0e414b2d60883a1c1ae0bd53378789443c48676", Size: 23446485},
		sample:   "casa",
		source:   SpanishDictionarySourceInfo,
	},
	core.French: {
		base: "fr-fr", version: "fr-20261018", id: "wiktionary-fr-20261018",
		name:     "Wiktionary French-French",
		metadata: packageMetadata{URL: "https://github.com/xxyzz/wiktionary_stardict/releases/download/20261018/fr-fr.tar.zst", SHA: "f08c1004209f38aea1bb07c1363003159a200200e0343a59fe04463cde3e9513", Size: 86864423},
		sample:   "bonjour",
		source:   FrenchDictionarySourceInfo,
	},
	core.German: {
		base: "de-de", version: "de-20261018", id: "wiktionary-de-20261018",
		name:     "Wiktionary Deutsch-Deutsch",
		metadata: packageMetadata{URL: "https://github.com/xxyzz/wiktionary_stardict/releases/download/20261018/de-de.tar.zst", SHA: "f7d3bba12976b516435f2842752a2ff6efe4357446cdd19ed57e0db8ad101f48", Size: 44621681},
		sample:   "Haus",
		source:   GermanDictionarySourceInfo,
	},
}

// language returns the installer's language, or English when it is unset or
// has no descriptor.
func (i *Installer) language() core.Language {
	if _, ok := languagePackages[i.Language]; ok {
		return i.Language
	}
	return core.English
}

func (i *Installer) pkg() languagePackage { return languagePackages[i.language()] }

func (i *Installer) base() string          { return i.pkg().base }
func (i *Installer) version() string       { return i.pkg().version }
func (i *Installer) id() core.DictionaryID { return core.DictionaryID(i.pkg().id) }
func (i *Installer) metadata() packageMetadata {
	if i.packageOverride != nil {
		return *i.packageOverride
	}
	return i.pkg().metadata
}

func (i *Installer) CurrentIFO() string { return filepath.Join(i.Dir, i.version(), i.base()+".ifo") }

// Recover removes interrupted temporary installations only when no other
// process owns the shared download lock. It never touches installed data.
func (i *Installer) Recover() error {
	if _, err := os.Stat(i.Dir); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	lock := flock.New(filepath.Join(i.Dir, ".download.lock"))
	locked, err := lock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return nil
	}
	defer lock.Unlock()
	paths, err := filepath.Glob(filepath.Join(i.Dir, ".install-*"))
	if err != nil {
		return err
	}
	for _, name := range paths {
		if err := os.RemoveAll(name); err != nil {
			return err
		}
	}
	backup := filepath.Join(i.Dir, ".old-"+i.version())
	if _, err := os.Stat(i.CurrentIFO()); errors.Is(err, os.ErrNotExist) {
		if _, err := os.Stat(backup); err == nil {
			if err := os.Rename(backup, filepath.Join(i.Dir, i.version())); err != nil {
				return err
			}
		}
	}
	return nil
}
func (i *Installer) List(_ context.Context) ([]core.Dictionary, error) {
	err := i.validateInstalled()
	p := i.pkg()
	return []core.Dictionary{{ID: i.id(), Name: p.name, Language: i.language(), Source: p.source, Version: dictionaryVersion, License: "CC BY-SA 4.0", DownloadBytes: i.metadata().Size, Installed: err == nil}}, nil
}

func validateInstalled(dir string) error { return (&Installer{Dir: dir}).validateInstalled() }
func (i *Installer) validateInstalled() error {
	base := filepath.Join(i.Dir, i.version())
	for _, name := range []string{i.base() + ".ifo", i.base() + ".idx", i.base() + ".dict.dz", i.base() + ".syn"} {
		info, err := os.Stat(filepath.Join(base, name))
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || info.Size() == 0 {
			return errors.New("invalid dictionary file")
		}
	}
	d, err := stardict.Open(filepath.Join(base, i.base()+".ifo"), nil)
	if err != nil {
		return err
	}
	return d.Close()
}
func (i *Installer) Download(ctx context.Context, id core.DictionaryID, progress func(core.DownloadProgress)) error {
	if id != i.id() {
		return errors.New("unknown dictionary")
	}
	if !i.mu.TryLock() {
		return errors.New("download already in progress")
	}
	defer i.mu.Unlock()
	packageInfo := i.metadata()
	report := func(s core.DownloadState, n int64) {
		if progress != nil {
			progress(core.DownloadProgress{DictionaryID: id, State: s, BytesRead: n, TotalBytes: packageInfo.Size})
		}
	}
	if err := os.MkdirAll(i.Dir, 0700); err != nil {
		return err
	}
	processLock := flock.New(filepath.Join(i.Dir, ".download.lock"))
	locked, err := processLock.TryLock()
	if err != nil {
		return err
	}
	if !locked {
		return errors.New("download already in progress")
	}
	defer processLock.Unlock()
	temp, err := os.MkdirTemp(i.Dir, ".install-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, packageInfo.URL, nil)
	if err != nil {
		return err
	}
	client := i.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Minute}
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
	}
	file, err := os.Create(filepath.Join(temp, "archive"))
	if err != nil {
		return err
	}
	h := sha256.New()
	report(core.DownloadInProgress, 0)
	buf := make([]byte, 128*1024)
	var n int64
	for {
		nr, er := resp.Body.Read(buf)
		if nr > 0 {
			n += int64(nr)
			if n > packageInfo.Size {
				file.Close()
				return errors.New("archive exceeds expected size")
			}
			if _, err = io.MultiWriter(file, h).Write(buf[:nr]); err != nil {
				file.Close()
				return err
			}
			report(core.DownloadInProgress, n)
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			file.Close()
			return er
		}
	}
	if err = file.Close(); err != nil {
		return err
	}
	if n != packageInfo.Size || hex.EncodeToString(h.Sum(nil)) != packageInfo.SHA {
		return errors.New("dictionary checksum verification failed")
	}
	report(core.DownloadInstalling, n)
	if err = extractDictionaryBase(filepath.Join(temp, "archive"), temp, i.base()); err != nil {
		return err
	}
	d, err := stardict.Open(filepath.Join(temp, i.base()+".ifo"), nil)
	if err != nil {
		return fmt.Errorf("invalid dictionary: %w", err)
	}
	entries, err := d.Search(i.pkg().sample)
	if err != nil || len(entries) == 0 || strings.TrimSpace(entries[0].Data().String()) == "" {
		_ = d.Close()
		return errors.New("dictionary contents could not be validated")
	}
	if err = d.Close(); err != nil {
		return err
	}
	if err = os.Remove(filepath.Join(temp, "archive")); err != nil {
		return err
	}
	// Immutable version directories make the initial installation atomic. Existing
	// valid copies are retained instead of being replaced during a retry.
	target := filepath.Join(i.Dir, i.version())
	if i.validateInstalled() == nil {
		report(core.DownloadComplete, n)
		return nil
	}
	backup := filepath.Join(i.Dir, ".old-"+i.version())
	if _, statErr := os.Stat(target); statErr == nil {
		if _, err = os.Stat(backup); err == nil {
			return errors.New("dictionary recovery directory already exists")
		}
		if err = os.Rename(target, backup); err != nil {
			return err
		}
		defer func() {
			if _, e := os.Stat(target); os.IsNotExist(e) {
				_ = os.Rename(backup, target)
			}
		}()
	}
	if err = os.Rename(temp, target); err != nil {
		return err
	}
	_ = os.RemoveAll(backup)
	report(core.DownloadComplete, n)
	return nil
}
func extractDictionary(archive, dest string) error {
	return extractDictionaryBase(archive, dest, "en-en")
}
func extractDictionaryBase(archive, dest, base string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	z, err := zstd.NewReader(f, zstd.WithDecoderMaxMemory(512<<20))
	if err != nil {
		return err
	}
	defer z.Close()
	t := tar.NewReader(z)
	wanted := map[string]bool{base + ".ifo": false, base + ".idx": false, base + ".dict.dz": false, base + ".syn": false}
	var total int64
	for {
		h, e := t.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		name := strings.TrimPrefix(h.Name, "./")
		clean := path.Clean(name)
		if strings.HasPrefix(name, "/") || clean == ".." || strings.HasPrefix(clean, "../") || strings.Contains(name, "\\") {
			return errors.New("unsafe archive path")
		}
		if h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir {
			return errors.New("unsupported archive entry")
		}
		if h.Size < 0 {
			return errors.New("invalid archive size")
		}
		total += h.Size
		if total > 1024<<20 {
			return errors.New("archive exceeds extraction limit")
		}
		if _, ok := wanted[clean]; !ok {
			continue
		}
		if wanted[clean] {
			return errors.New("duplicate dictionary file")
		}
		wanted[clean] = true
		out, e := os.OpenFile(filepath.Join(dest, clean), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, t)
		closeErr := out.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
	}
	for _, ok := range wanted {
		if !ok {
			return errors.New("dictionary archive missing required file")
		}
	}
	return nil
}

func (i *Installer) Find(ctx context.Context, id core.DictionaryID) (core.Dictionary, bool, error) {
	list, err := i.List(ctx)
	if err != nil {
		return core.Dictionary{}, false, err
	}
	for _, d := range list {
		if d.ID == id {
			return d, true, nil
		}
	}
	return core.Dictionary{}, false, nil
}
func (i *Installer) Install(ctx context.Context, id core.DictionaryID, progress func(core.DownloadProgress)) error {
	return i.Download(ctx, id, progress)
}
