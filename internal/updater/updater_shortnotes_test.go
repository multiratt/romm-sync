package updater

import (
	"reflect"
	"testing"
)

func TestExtractShortNotesHighlightsAndFallback(t *testing.T) {
	bodyWithHighlights := `## Highlights
- Auto-detect BIOS and prefer official dumps
- New unified **Play & BIOS** cards with ` + "`Sync BIOS`" + `
- See [Release Page](https://example.com/rel) for details

## Full Changelog
- Lots of technical detail 1
- Lots of technical detail 2
`
	got := ExtractShortNotes(bodyWithHighlights)
	want := []string{
		"Auto-detect BIOS and prefer official dumps",
		"New unified Play & BIOS cards with Sync BIOS",
		"See Release Page for details",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}

	legacyBody := `## What's Changed in v0.9.4
- **Controller**: Universal trigger mapping
- Fixed ` + "`navigationBars`" + ` inset overlap
`
	gotLegacy := ExtractShortNotes(legacyBody)
	if len(gotLegacy) != 2 || gotLegacy[0] != "Controller: Universal trigger mapping" {
		t.Fatalf("unexpected legacy short notes: %#v", gotLegacy)
	}
}
