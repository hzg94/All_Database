package indexer

import (
	"testing"

	"jumai/internal/model"
)

func TestParseTorznabAndRSSFeeds(t *testing.T) {
	capsXML := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<caps>
  <server title="AnimeTosho Torznab" version="1.3"/>
  <searching>
    <search available="yes" supportedParams="q"/>
    <tv-search available="yes" supportedParams="q,season,ep"/>
  </searching>
</caps>`)
	serverTitle, caps, ok := parseTorznabCaps(capsXML)
	if !ok || serverTitle != "AnimeTosho Torznab" || len(caps) < 2 {
		t.Fatalf("unexpected caps parse result: ok=%v title=%s caps=%v", ok, serverTitle, caps)
	}

	idx := model.Indexer{
		ID:       "idx-1",
		Name:     "AnimeTosho",
		Protocol: "Torrent",
	}
	torznabFeed := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0" xmlns:torznab="http://torznab.com/schemas/2015/feed">
  <channel>
    <title>Feed</title>
    <item>
      <title>[GroupA] Sample Show - 04 (1080p).mkv</title>
      <guid>item-1001</guid>
      <pubDate>Tue, 08 Dec 2026 06:00:00 +0000</pubDate>
      <torznab:attr name="seeders" value="185"/>
      <torznab:attr name="peers" value="205"/>
      <torznab:attr name="size" value="1481763717"/>
    </item>
  </channel>
</rss>`)
	items, err := parseRSSOrAtomItems(torznabFeed, idx)
	if err != nil || len(items) != 1 {
		t.Fatalf("parseRSSOrAtomItems failed: err=%v len=%d", err, len(items))
	}
	if items[0].Seeders != 185 || items[0].Leechers != 20 || !items[0].SeedersKnown {
		t.Fatalf("unexpected torznab attrs: %+v", items[0])
	}
	if items[0].Quality != model.QualityWEBDL1080p || items[0].ReleaseGroup != "GroupA" {
		t.Fatalf("unexpected parsed metadata: %+v", items[0])
	}

	mikanFeed := []byte(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0">
  <channel>
    <title>Mikan Project</title>
    <item>
      <guid isPermaLink="false">item-04</guid>
      <title>[SubTeam] 测试番剧 - 04 [1080P][WEB-DL][CHT][MP4]</title>
      <description>[SubTeam] 测试番剧 - 04 [1080P][418.5 MB]</description>
    </item>
  </channel>
</rss>`)
	mItems, err := parseRSSOrAtomItems(mikanFeed, model.Indexer{ID: "idx-mikan", Name: "Mikan", Protocol: "Torrent"})
	if err != nil || len(mItems) != 1 {
		t.Fatalf("mikan parse failed: err=%v len=%d", err, len(mItems))
	}
	if mItems[0].SeedersKnown {
		t.Fatalf("expected SeedersKnown=false for pure RSS")
	}
	if mItems[0].Language != "繁中字幕" || mItems[0].SizeGB < 0.40 {
		t.Fatalf("unexpected mikan metadata: %+v", mItems[0])
	}

	ser := model.Series{Title: "测试番剧", OriginalTitle: "Test Anime", SeriesType: model.SeriesAnime}
	ep := model.Episode{SeasonNumber: 1, EpisodeNumber: 4}
	if !MatchesEpisode(mItems[0].Title, ser, ep) {
		t.Fatalf("expected MatchesEpisode to match episode 04")
	}
}
