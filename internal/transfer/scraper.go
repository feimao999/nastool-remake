package transfer

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/feimao999/nastool-remake/internal/recognizer"
)

const defaultTMDBImageBase = "https://image.tmdb.org/t/p/original"

// Scraper writes Kodi/Emby-compatible NFO metadata and downloads artwork into library folders.
type Scraper struct {
	imageBaseURL string
}

// NewScraper creates a metadata/artwork scraper.
func NewScraper() *Scraper {
	return &Scraper{imageBaseURL: defaultTMDBImageBase}
}

type movieNFO struct {
	XMLName       xml.Name    `xml:"movie"`
	DateAdded     string      `xml:"dateadded,omitempty"`
	Title         string      `xml:"title"`
	OriginalTitle string      `xml:"originaltitle,omitempty"`
	Year          string      `xml:"year,omitempty"`
	Premiered     string      `xml:"premiered,omitempty"`
	Plot          string      `xml:"plot,omitempty"`
	Outline       string      `xml:"outline,omitempty"`
	Rating        float64     `xml:"rating,omitempty"`
	Genres        []string    `xml:"genre,omitempty"`
	TMDBID        int         `xml:"tmdbid,omitempty"`
	UniqueIDs     []uniqueIDN `xml:"uniqueid,omitempty"`
}

type tvshowNFO struct {
	XMLName       xml.Name    `xml:"tvshow"`
	DateAdded     string      `xml:"dateadded,omitempty"`
	Title         string      `xml:"title"`
	OriginalTitle string      `xml:"originaltitle,omitempty"`
	Year          string      `xml:"year,omitempty"`
	Premiered     string      `xml:"premiered,omitempty"`
	Plot          string      `xml:"plot,omitempty"`
	Outline       string      `xml:"outline,omitempty"`
	Rating        float64     `xml:"rating,omitempty"`
	Genres        []string    `xml:"genre,omitempty"`
	TMDBID        int         `xml:"tmdbid,omitempty"`
	TVDBID        int         `xml:"tvdbid,omitempty"`
	Season        int         `xml:"season"`
	Episode       int         `xml:"episode"`
	UniqueIDs     []uniqueIDN `xml:"uniqueid,omitempty"`
}

type seasonNFO struct {
	XMLName      xml.Name `xml:"season"`
	DateAdded    string   `xml:"dateadded,omitempty"`
	Title        string   `xml:"title"`
	Plot         string   `xml:"plot,omitempty"`
	Outline      string   `xml:"outline,omitempty"`
	Premiered    string   `xml:"premiered,omitempty"`
	ReleaseDate  string   `xml:"releasedate,omitempty"`
	Year         string   `xml:"year,omitempty"`
	SeasonNumber int      `xml:"seasonnumber"`
}

type episodeNFO struct {
	XMLName   xml.Name    `xml:"episodedetails"`
	DateAdded string      `xml:"dateadded,omitempty"`
	Title     string      `xml:"title"`
	Plot      string      `xml:"plot,omitempty"`
	Outline   string      `xml:"outline,omitempty"`
	Aired     string      `xml:"aired,omitempty"`
	Season    int         `xml:"season"`
	Episode   int         `xml:"episode"`
	Rating    float64     `xml:"rating,omitempty"`
	TMDBID    int         `xml:"tmdbid,omitempty"`
	UniqueIDs []uniqueIDN `xml:"uniqueid,omitempty"`
}

type uniqueIDN struct {
	Type    string `xml:"type,attr"`
	Default string `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

// Scrape writes NFO files and downloads poster/fanart/season/episode images when enabled.
func (sc *Scraper) Scrape(ctx context.Context, settings Settings, proxyURL, destVideoPath, showRootDir string, info *recognizer.TMDBInfo, parsed recognizer.ParsedMeta) {
	if info == nil || info.ID <= 0 {
		return
	}
	now := time.Now().Format("2006-01-02 15:04:05")
	videoDir := filepath.Dir(destVideoPath)
	videoStem := strings.TrimSuffix(destVideoPath, filepath.Ext(destVideoPath))

	if info.Type == recognizer.MediaTypeMovie {
		if settings.ScrapeNFO {
			doc := movieNFO{
				DateAdded:     now,
				Title:         info.Title,
				OriginalTitle: info.OriginalTitle,
				Year:          info.Year,
				Premiered:     info.ReleaseDate,
				Plot:          info.Overview,
				Outline:       info.Overview,
				Rating:        info.VoteAverage,
				Genres:        info.Genres,
				TMDBID:        info.ID,
				UniqueIDs:     buildUniqueIDs(info),
			}
			_ = writeXMLIfNeeded(videoStem+".nfo", doc, settings.OverwriteMode == OverwriteAlways)
		}
		if settings.ScrapeImages {
			sc.downloadImage(ctx, proxyURL, info.PosterPath, filepath.Join(videoDir, "poster.jpg"), settings.OverwriteMode == OverwriteAlways)
			sc.downloadImage(ctx, proxyURL, info.BackdropPath, filepath.Join(videoDir, "fanart.jpg"), settings.OverwriteMode == OverwriteAlways)
		}
		return
	}

	// TV / Anime show NFO & artwork
	if showRootDir == "" {
		showRootDir = filepath.Dir(videoDir)
	}
	seasonNum := parsed.SeasonNumber()

	if settings.ScrapeNFO {
		showDoc := tvshowNFO{
			DateAdded:     now,
			Title:         info.Title,
			OriginalTitle: info.OriginalTitle,
			Year:          info.Year,
			Premiered:     info.ReleaseDate,
			Plot:          info.Overview,
			Outline:       info.Overview,
			Rating:        info.VoteAverage,
			Genres:        info.Genres,
			TMDBID:        info.ID,
			TVDBID:        info.TVDBID,
			Season:        -1,
			Episode:       -1,
			UniqueIDs:     buildUniqueIDs(info),
		}
		_ = writeXMLIfNeeded(filepath.Join(showRootDir, "tvshow.nfo"), showDoc, false)

		seasonTitle := info.SeasonName
		if seasonNum == 0 {
			seasonTitle = "Specials"
		} else if seasonTitle == "" {
			seasonTitle = fmt.Sprintf("第 %d 季", seasonNum)
		}
		seasonDoc := seasonNFO{
			DateAdded:    now,
			Title:        seasonTitle,
			Plot:         info.SeasonOverview,
			Outline:      info.SeasonOverview,
			Premiered:    info.SeasonAirDate,
			ReleaseDate:  info.SeasonAirDate,
			Year:         info.Year,
			SeasonNumber: seasonNum,
		}
		_ = writeXMLIfNeeded(filepath.Join(videoDir, "season.nfo"), seasonDoc, false)

		if len(parsed.Episodes) > 0 {
			epTitle := info.EpisodeTitle
			if epTitle == "" {
				epTitle = fmt.Sprintf("第 %d 集", parsed.Episodes[0])
			}
			epDoc := episodeNFO{
				DateAdded: now,
				Title:     epTitle,
				Plot:      info.EpisodeOverview,
				Outline:   info.EpisodeOverview,
				Aired:     info.EpisodeAirDate,
				Season:    seasonNum,
				Episode:   parsed.Episodes[0],
				Rating:    info.EpisodeRating,
				TMDBID:    info.ID,
				UniqueIDs: []uniqueIDN{{Type: "tmdb", Default: "true", Value: fmt.Sprintf("%d", info.ID)}},
			}
			_ = writeXMLIfNeeded(videoStem+".nfo", epDoc, settings.OverwriteMode == OverwriteAlways)
		}
	}

	if settings.ScrapeImages {
		sc.downloadImage(ctx, proxyURL, info.PosterPath, filepath.Join(showRootDir, "poster.jpg"), false)
		sc.downloadImage(ctx, proxyURL, info.BackdropPath, filepath.Join(showRootDir, "fanart.jpg"), false)
		if info.SeasonPosterPath != "" {
			seasonImg := fmt.Sprintf("season%02d-poster.jpg", seasonNum)
			sc.downloadImage(ctx, proxyURL, info.SeasonPosterPath, filepath.Join(showRootDir, seasonImg), false)
		}
		if info.EpisodeStillPath != "" {
			sc.downloadImage(ctx, proxyURL, info.EpisodeStillPath, videoStem+"-thumb.jpg", false)
		}
	}
}

// MaybeWriteCollectionGuide writes 《文件夹内容说明.txt》 once for multi-file folder transfers when AI is enabled.
func MaybeWriteCollectionGuide(ctx context.Context, ai *recognizer.AIClient, aiCfg recognizer.AIConfig, proxyURL, srcDir, primaryRoot, showTitle string, allRelFiles, transferredItems, skippedPeripherals []string) string {
	if ai == nil || !aiCfg.Enabled || srcDir == "" || primaryRoot == "" {
		return ""
	}
	if len(transferredItems) == 0 {
		return ""
	}
	txtPath := filepath.Join(primaryRoot, "文件夹内容说明.txt")
	if _, err := os.Stat(txtPath); err == nil {
		return ""
	}
	headerTitle := strings.TrimSpace(showTitle)
	if headerTitle == "" {
		headerTitle = filepath.Base(primaryRoot)
	}
	body, err := ai.GenerateFolderSummary(ctx, aiCfg, proxyURL, headerTitle, filepath.Base(srcDir), allRelFiles, transferredItems, skippedPeripherals)
	if err != nil || strings.TrimSpace(body) == "" {
		return ""
	}
	header := fmt.Sprintf("《%s》合集文件夹结构与转移说明\n原下载目录：%s\n%s\n\n", headerTitle, srcDir, strings.Repeat("=", 56))
	if err := os.WriteFile(txtPath, []byte(header+body+"\n"), 0o644); err != nil {
		return ""
	}
	return txtPath
}

func buildUniqueIDs(info *recognizer.TMDBInfo) []uniqueIDN {
	ids := []uniqueIDN{
		{Type: "tmdb", Default: "true", Value: fmt.Sprintf("%d", info.ID)},
	}
	if info.IMDBID != "" {
		ids = append(ids, uniqueIDN{Type: "imdb", Value: info.IMDBID})
	}
	if info.TVDBID > 0 {
		ids = append(ids, uniqueIDN{Type: "tvdb", Value: fmt.Sprintf("%d", info.TVDBID)})
	}
	return ids
}

func writeXMLIfNeeded(path string, doc any, overwrite bool) error {
	if !overwrite {
		if _, err := os.Stat(path); err == nil {
			return nil
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := xml.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	content := append([]byte(xml.Header), raw...)
	content = append(content, '\n')
	return os.WriteFile(path, content, 0o644)
}

func (sc *Scraper) downloadImage(ctx context.Context, proxyURL, tmdbPath, destPath string, overwrite bool) {
	if strings.TrimSpace(tmdbPath) == "" || strings.TrimSpace(destPath) == "" {
		return
	}
	if !overwrite {
		if _, err := os.Stat(destPath); err == nil {
			return
		}
	}
	base := strings.TrimRight(sc.imageBaseURL, "/")
	if !strings.HasPrefix(tmdbPath, "/") {
		tmdbPath = "/" + tmdbPath
	}
	fullURL := base + tmdbPath

	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	client := &http.Client{Timeout: 20 * time.Second, Transport: transport}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fullURL, nil)
	if err != nil {
		return
	}
	resp, err := client.Do(req)
	if err != nil {
		return
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return
	}
	if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
		return
	}
	tmp := destPath + ".img.tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return
	}
	if _, err := io.Copy(f, io.LimitReader(resp.Body, 16<<20)); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	_ = f.Close()
	_ = os.Rename(tmp, destPath)
}
