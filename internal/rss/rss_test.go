package rss

import "testing"

func TestParseXMLRSSAndAtomAndMatchRule(t *testing.T) {
	rssXML := []byte(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0"><channel><title>Mikan Feed</title>
<item><title>[ANi] Test Show - 01 [1080P][Baha]</title><link>https://example.com/1</link><enclosure url="https://example.com/1.torrent" length="524288000" type="application/x-bittorrent"/></item>
</channel></rss>`)

	feed, err := ParseXML(rssXML)
	if err != nil || feed.Title != "Mikan Feed" || len(feed.Items) != 1 {
		t.Fatalf("ParseXML RSS failed: feed=%+v err=%v", feed, err)
	}
	if feed.Items[0].Enclosure != "https://example.com/1.torrent" || feed.Items[0].SizeBytes != 524288000 {
		t.Fatalf("unexpected RSS item: %+v", feed.Items[0])
	}

	atomXML := []byte(`<?xml version="1.0" encoding="utf-8"?>
<feed xmlns="http://www.w3.org/2005/Atom"><title>Atom Feed</title>
<entry><title>Show E02 2160p</title><link rel="enclosure" href="magnet:?xt=urn:btih:abcdef"/></entry>
</feed>`)
	atomFeed, err := ParseXML(atomXML)
	if err != nil || atomFeed.Title != "Atom Feed" || len(atomFeed.Items) != 1 {
		t.Fatalf("ParseXML Atom failed: feed=%+v err=%v", atomFeed, err)
	}

	if ok, _ := MatchRule("[ANi] Test Show - 01 [1080P]", 500<<20, "1080P", "HEVC", 100, 2000); !ok {
		t.Fatalf("expected include rule to match")
	}
	if ok, _ := MatchRule("[ANi] Test Show - 01 [1080P][HEVC]", 500<<20, "1080P", "HEVC", 100, 2000); ok {
		t.Fatalf("expected exclude rule to reject")
	}
}
