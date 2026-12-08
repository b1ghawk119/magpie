package update

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yetone/magpie/internal/settings"
)

// The fork publishes full manifests on update-feed. Both fallback and
// GitHub-only must select that channel's +hawk release and verify its file.
func TestForkChannelFallback(t *testing.T) {
	const version = "0.1.5915+hawk.2"
	for _, channel := range []string{settings.UpdateStable, settings.UpdateDaily} {
		for _, src := range []string{"", settings.UpdateSourceGitHub} {
			for _, limited := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s source=%s limited=%v", channel, src, limited), func(t *testing.T) {
					w := newFallbackWorld(t, version)
					w.newest = "v0.1.5999+hawk.1"
					w.limited = limited
					manifest, err := json.Marshal(Release{
						Version: version,
						URL:     "https://github.com/b1ghawk119/magpie/releases/tag/v" + version,
						Signed:  &Signed{Sums: w.sums, Sig: w.sig},
						Assets: map[string]Asset{
							w.asset: {URL: "https://github.com/b1ghawk119/magpie/releases/download/v" + version + "/" + w.asset},
						},
					})
					if err != nil {
						t.Fatal(err)
					}
					w.picks[channel] = string(manifest)
					sourceFor(t, src)
					stableFor(t, channel)
					rel, err := Latest(context.Background())
					if err != nil {
						t.Fatal(err)
					}
					if rel.Version != version || rel.Signed == nil || w.latestHits.Load() != 0 {
						t.Fatalf("release %+v, newest asked %d", rel, w.latestHits.Load())
					}
					if w.pickAPIHits.Load() == 0 || limited && w.pickRawHits.Load() == 0 {
						t.Fatalf("channel API %d, raw %d", w.pickAPIHits.Load(), w.pickRawHits.Load())
					}
					asset := rel.Assets[w.asset]
					if !strings.Contains(asset.URL, "/b1ghawk119/magpie/releases/download/v"+version+"/") {
						t.Fatalf("file outside the selected fork release: %s", asset.URL)
					}
					staged, err := stageBinaryFor(context.Background(), asset, filepath.Join(t.TempDir(), "magpie"))
					if err != nil {
						t.Fatal(err)
					}
					got, err := os.ReadFile(staged)
					if err != nil || string(got) != string(w.body) || w.dlHits.Load() != 1 {
						t.Fatalf("staged %q, err %v, downloads %d", got, err, w.dlHits.Load())
					}
				})
			}
		}
	}
}
