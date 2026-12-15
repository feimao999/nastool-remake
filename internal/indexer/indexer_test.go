package indexer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestBuiltinIndexerSettingsAndSearch(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel><title>Mock Nyaa</title>
<item>
  <title>[SubsPlease] Frieren - 01 (1080p).mkv</title>
  <link>https://example.local/view/1</link>
  <enclosure url="https://example.local/dl/1.torrent" length="1500000000" type="application/x-bittorrent" />
</item>
</channel></rss>`))
	}))
	defer rssSrv.Close()

	htmlSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><body><table>
<tr>
  <td><a href="/ep/123">Severance S01E01 1080p WEB-DL</a></td>
  <td><a href="magnet:?xt=urn:btih:ABCDEF1234567890">Magnet</a></td>
  <td>1.8 GB</td>
</tr>
</table></body></html>`))
	}))
	defer htmlSrv.Close()

	svc := NewService(database, nil)
	ctx := context.Background()

	def, err := svc.GetSettings(ctx)
	if err != nil {
		t.Fatalf("get default settings: %v", err)
	}
	if len(def.Sites) != 9 {
		t.Fatalf("expected 9 public builtin sites, got %d", len(def.Sites))
	}

	// Enable only nyaa (RSS) and eztv (HTML) pointed at local mock servers.
	for i := range def.Sites {
		def.Sites[i].Enabled = false
		if def.Sites[i].ID == "nyaa" {
			def.Sites[i].Enabled = true
			def.Sites[i].CustomDomain = rssSrv.URL
		}
		if def.Sites[i].ID == "eztv" {
			def.Sites[i].Enabled = true
			def.Sites[i].CustomDomain = htmlSrv.URL
		}
	}
	def.UseProxy = false
	if _, err := svc.SaveSettings(ctx, def); err != nil {
		t.Fatalf("save settings: %v", err)
	}

	msg, err := svc.TestSite(ctx, "nyaa", rssSrv.URL, false)
	if err != nil || msg == "" {
		t.Fatalf("expected nyaa test ok, got msg=%q err=%v", msg, err)
	}

	hits, err := svc.SearchEnabled(ctx, "Frieren")
	if err != nil {
		t.Fatalf("search enabled: %v", err)
	}
	if len(hits) != 2 {
		t.Fatalf("expected 2 merged hits from RSS + HTML indexers, got %d: %+v", len(hits), hits)
	}
}
