package settingscatalog

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"
)

func TestFineTuneMatchesBrowser(t *testing.T) {
	raw, err := os.ReadFile("../../../web/src/settings/fineTune.json")
	if err != nil {
		t.Fatal(err)
	}
	var web struct {
		Fields   map[string][]string `json:"fields"`
		Sections []string            `json:"sections"`
		Options  map[string][]string `json:"options"`
	}
	if err := json.Unmarshal(raw, &web); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(web.Fields, fineFields) || !reflect.DeepEqual(web.Sections, fineSections) || !reflect.DeepEqual(web.Options, fineOptions) {
		t.Fatal("web/src/settings/fineTune.json differs from levels.go")
	}
}

// A form must never hide a field it requires, and every listed name must exist.
func TestFineTuneOptions(t *testing.T) {
	found := map[string]bool{}
	for _, s := range Sections() {
		key := s.Package + "/" + s.Type
		for _, o := range s.Options {
			if o.Level == LevelAdvanced {
				found[key+"/"+o.Name] = true
				if o.Required && o.Default == "" {
					t.Errorf("%s: required option %s is in Fine-tune", key, o.Name)
				}
			}
		}
	}
	for key, names := range fineOptions {
		for _, n := range names {
			if !found[key+"/"+n] {
				t.Errorf("fineOptions names %s/%s, which no section has", key, n)
			}
		}
	}
	all := Sections()
	for _, key := range fineSections {
		if !slices.ContainsFunc(all, func(s CatalogSection) bool { return s.Package+"/"+s.Type == key }) {
			t.Errorf("fineSections names %s, which the catalog lacks", key)
		}
	}
}
