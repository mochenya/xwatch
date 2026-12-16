package fxembed

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
)

var articleURLPattern = regexp.MustCompile(`https?://(?:(?:www|mobile)\.)?(?:x|twitter)\.com/i/article/\d+`)

type profile struct {
	ID         string `json:"id"`
	ScreenName string `json:"screen_name"`
	Name       string `json:"name"`
}
type status struct {
	Type             string          `json:"type"`
	ID               string          `json:"id"`
	URL              string          `json:"url"`
	Text             string          `json:"text"`
	CreatedTimestamp int64           `json:"created_timestamp"`
	CreatedAt        string          `json:"created_at"`
	Author           profile         `json:"author"`
	RepostedBy       *profile        `json:"reposted_by"`
	ReplyingTo       json.RawMessage `json:"replying_to"`
	ReplyingToStatus string          `json:"replying_to_status"`
	Quote            json.RawMessage `json:"quote"`
	Media            struct {
		All []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"all"`
	} `json:"media"`
	Article *struct {
		Title       string `json:"title"`
		PreviewText string `json:"preview_text"`
		CoverMedia  *struct {
			MediaInfo struct {
				OriginalImgURL string `json:"original_img_url"`
			} `json:"media_info"`
		} `json:"cover_media"`
		Content struct {
			Blocks []struct {
				Text string `json:"text"`
			} `json:"blocks"`
		} `json:"content"`
	} `json:"article"`
}

func decodeRecord(raw json.RawMessage) (*provider.FetchedRecord, *provider.AccountProfile, error) {
	var s status
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, nil, err
	}
	if s.Type == "tombstone" || s.ID == "" {
		return nil, nil, nil
	}
	p, err := decodePost(raw, 0)
	if err != nil {
		return nil, nil, err
	}
	typ := domain.Original
	account := s.Author
	if s.RepostedBy != nil {
		typ = domain.Repost
		account = *s.RepostedBy
	} else if len(s.ReplyingTo) > 0 && string(s.ReplyingTo) != "null" {
		typ = domain.Reply
	} else if len(s.Quote) > 0 && string(s.Quote) != "null" {
		typ = domain.Quote
	}
	var profile *provider.AccountProfile
	if account.ID != "" && account.ScreenName != "" {
		profile = &provider.AccountProfile{PlatformID: account.ID, Username: account.ScreenName, DisplayName: account.Name}
	}
	return &provider.FetchedRecord{Type: typ, Post: *p}, profile, nil
}
func decodePost(raw json.RawMessage, depth int) (*domain.Post, error) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var s status
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, fmt.Errorf("解析帖子: %w", err)
	}
	if s.Type == "tombstone" || s.ID == "" {
		return nil, nil
	}
	published := time.Unix(s.CreatedTimestamp, 0).UTC()
	if s.CreatedTimestamp == 0 {
		t, err := time.Parse(time.RubyDate, s.CreatedAt)
		if err != nil {
			return nil, fmt.Errorf("帖子 %s 发布时间无效: %w", s.ID, err)
		}
		published = t.UTC()
	}
	replyID := s.ReplyingToStatus
	if len(s.ReplyingTo) > 0 && string(s.ReplyingTo) != "null" {
		var reply struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(s.ReplyingTo, &reply); err != nil {
			return nil, fmt.Errorf("解析回复目标: %w", err)
		}
		if reply.Status != "" {
			replyID = reply.Status
		}
	}
	p := domain.Post{ID: s.ID, URL: s.URL, AuthorID: s.Author.ID, AuthorUsername: s.Author.ScreenName, AuthorName: s.Author.Name, Content: s.Text, PublishedAt: published, ReplyToPostID: replyID, RawJSON: string(raw)}
	for _, m := range s.Media.All {
		if m.URL != "" && (m.Type == "photo" || m.Type == "video" || m.Type == "gif") {
			p.Media = append(p.Media, domain.MediaItem{Type: m.Type, URL: m.URL})
		}
	}
	if s.Article != nil {
		if s.Article.CoverMedia != nil {
			appendUniqueMedia(&p.Media, domain.MediaItem{Type: "photo", URL: strings.TrimSpace(s.Article.CoverMedia.MediaInfo.OriginalImgURL)})
		}
		blocks := make([]string, 0, len(s.Article.Content.Blocks))
		for _, b := range s.Article.Content.Blocks {
			if text := strings.TrimSpace(b.Text); text != "" {
				blocks = append(blocks, text)
			}
		}
		p.ContentIncomplete = len(blocks) == 0
		p.FullArticle = len(blocks) > 0
		pieces := []string{}
		title := strings.TrimSpace(s.Article.Title)
		// 保留作者发帖时附带的外层导语，但移除冗余的站内文章跳转链接。
		intro := strings.TrimSpace(articleURLPattern.ReplaceAllString(s.Text, ""))
		if intro != "" && intro != title {
			pieces = append(pieces, intro)
		}
		if title != "" {
			pieces = append(pieces, title)
		}
		if len(blocks) > 0 {
			pieces = append(pieces, blocks...)
		} else if preview := strings.TrimSpace(s.Article.PreviewText); preview != "" {
			pieces = append(pieces, preview)
		}
		if len(pieces) > 0 {
			p.Content = strings.Join(pieces, "\n\n")
		}
	}
	if depth < 2 {
		q, err := decodePost(s.Quote, depth+1)
		if err != nil {
			return nil, err
		}
		if q != nil {
			p.QuotedPost = q
		}
	}
	return &p, nil
}

func appendUniqueMedia(items *[]domain.MediaItem, item domain.MediaItem) {
	if item.URL == "" {
		return
	}
	for _, existing := range *items {
		if existing.URL == item.URL {
			return
		}
	}
	*items = append(*items, item)
}
