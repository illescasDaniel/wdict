package adapters

import (
	"context"
	"errors"
	"github.com/illescasDaniel/wdict/internal/core"
)

// Catalog routes fixed IDs to independent installers.
type Catalog struct{ English, Spanish, French, German *Installer }

// installers lists the installers in the fixed catalog order; nil entries are skipped.
func (c *Catalog) installers() []*Installer {
	return []*Installer{c.English, c.Spanish, c.French, c.German}
}

func (c *Catalog) List(ctx context.Context) ([]core.Dictionary, error) {
	var out []core.Dictionary
	for _, i := range c.installers() {
		if i == nil {
			continue
		}
		list, err := i.List(ctx)
		if err != nil {
			return nil, err
		}
		out = append(out, list...)
	}
	return out, nil
}
func (c *Catalog) Find(ctx context.Context, id core.DictionaryID) (core.Dictionary, bool, error) {
	for _, i := range c.installers() {
		if i == nil {
			continue
		}
		d, ok, e := i.Find(ctx, id)
		if e != nil || ok {
			return d, ok, e
		}
	}
	return core.Dictionary{}, false, nil
}
func (c *Catalog) Install(ctx context.Context, id core.DictionaryID, progress func(core.DownloadProgress)) error {
	for _, i := range c.installers() {
		if i == nil {
			continue
		}
		if id == i.id() {
			return i.Install(ctx, id, progress)
		}
	}
	return errors.New("unknown dictionary")
}
