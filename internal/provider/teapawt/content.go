package teapawt

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"

	"github.com/mochenya/xwatch/internal/domain"
	"github.com/mochenya/xwatch/internal/provider"
)

func attr(n *html.Node, key string) string {
	if n != nil {
		for _, a := range n.Attr {
			if a.Key == key {
				return a.Val
			}
		}
	}
	return ""
}

func hasClass(n *html.Node, key string) bool {
	return strings.Contains(" "+attr(n, "class")+" ", " "+key+" ")
}

func class(root *html.Node, key string) *html.Node {
	if root != nil {
		for n := range root.Descendants() {
			if hasClass(n, key) {
				return n
			}
		}
	}
	return nil
}

func tag(root *html.Node, key string) *html.Node {
	if root != nil {
		for n := range root.Descendants() {
			if n.Type == html.ElementNode && n.Data == key {
				return n
			}
		}
	}
	return nil
}

func text(root *html.Node) string {
	if root == nil {
		return ""
	}
	var b strings.Builder
	for n := range root.Descendants() {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		} else if n.Data == "br" || n.Data == "p" || n.Data == "hr" {
			b.WriteByte('\n')
		}
	}
	return strings.TrimSpace(b.String())
}

// 仅替换被省略的外链，保留提及、话题和作者自定义的链接文字。
func bodyText(root *html.Node) string {
	if root == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
			return
		}
		switch n.Data {
		case "br", "p", "hr":
			b.WriteByte('\n')
		case "a":
			label := text(n)
			if strings.HasSuffix(label, "…") || strings.HasSuffix(label, "...") {
				href := attr(n, "href")
				if u, err := url.Parse(href); err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil {
					b.WriteString(href)
					return
				}
			}
		}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
	}
	walk(root)
	return strings.TrimSpace(b.String())
}

var permalink = regexp.MustCompile("^/([a-zA-Z0-9_]{1,15})/status/([0-9]{1,20})/?$")

func linkedPost(link string) (domain.Post, error) {
	u, err := url.Parse(link)
	if err != nil {
		return domain.Post{}, invalid("帖子链接无效")
	}
	m := permalink.FindStringSubmatch(u.Path)
	if m == nil {
		return domain.Post{}, invalid("无法识别帖子链接")
	}
	p := domain.Post{ID: m[2], AuthorUsername: m[1], URL: "https://x.com/" + m[1] + "/status/" + m[2]}
	// 引用块没有发布时间，现代 X 帖子的 Snowflake 高位记录毫秒时间戳。
	if id, err := strconv.ParseInt(p.ID, 10, 64); err == nil && id >= 1<<32 {
		p.PublishedAt = time.UnixMilli((id >> 22) + 1288834974657).UTC()
	}
	return p, nil
}

func media(root *html.Node, rss bool) []domain.MediaItem {
	var out []domain.MediaItem
	for n := range root.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		var kind, src string
		switch {
		case n.Data == "source":
			kind, src = "video", attr(n, "src")
		case hasClass(n, "still-image"):
			kind, src = "photo", attr(n, "href")
		case n.Data == "img" && rss:
			kind, src = "photo", attr(n, "src")
		default:
			continue
		}
		if strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
			out = append(out, domain.MediaItem{Type: kind, URL: src})
		}
	}
	return out
}

func raw(key, value string) string {
	b, _ := json.Marshal(map[string]string{key: value})
	return string(b)
}

func rssBody(root *html.Node, p *domain.Post, depth int) error {
	if block := tag(root, "blockquote"); block != nil {
		block.Parent.RemoveChild(block)
		if depth < 2 {
			var link string
			for n := range block.Descendants() {
				if n.Data == "cite" {
					link = attr(tag(n, "a"), "href")
				}
			}
			quote, err := linkedPost(link)
			if err != nil || quote.PublishedAt.IsZero() {
				return invalid("引用帖缺少有效链接或时间")
			}
			if heading := tag(block, "b"); heading != nil {
				quote.AuthorName = strings.TrimSuffix(text(heading), " (@"+quote.AuthorUsername+")")
				heading.Parent.RemoveChild(heading)
			}
			var footer *html.Node
			for n := range block.Descendants() {
				if n.Data == "footer" {
					footer = n
				}
			}
			if footer != nil {
				footer.Parent.RemoveChild(footer)
			}
			quote.RawJSON = p.RawJSON
			if err = rssBody(block, &quote, depth+1); err != nil {
				return err
			}
			p.QuotedPost = &quote
		}
	}
	p.Media = media(root, true)
	// RSS 将视频渲染为带 Video 标签的缩略图，标签不属于作者正文。
	for n := range root.Descendants() {
		if n.Data == "img" && n.Parent.Data == "a" && text(n.Parent) == "Video" {
			for child := n.Parent.FirstChild; child != nil; child = child.NextSibling {
				if child.Type == html.TextNode {
					child.Data = ""
				}
			}
		}
	}
	p.Content = bodyText(root)
	p.ContentIncomplete = articlePath(root) != ""
	return nil
}

func (it item) record(profile provider.AccountProfile) (provider.FetchedRecord, error) {
	var rec provider.FetchedRecord
	p, err := linkedPost(it.Link)
	if err != nil {
		return rec, err
	}
	p.PublishedAt, err = http.ParseTime(it.Date)
	if err != nil {
		return rec, invalid("RSS 发布时间无效")
	}
	p.RawJSON = raw("rss", it.Raw)
	root, err := html.Parse(strings.NewReader(strings.ReplaceAll(it.Description, "<br>\n", "<br>")))
	if err != nil {
		return rec, invalid("RSS 正文解析失败")
	}
	if err = rssBody(root, &p, 0); err != nil {
		return rec, err
	}
	if p.Content == "" && len(p.Media) == 0 && p.QuotedPost == nil {
		return rec, invalid("RSS 条目缺少可用内容")
	}
	own := strings.EqualFold(profile.Username, p.AuthorUsername)
	if own {
		p.AuthorID = profile.PlatformID
		p.AuthorName = profile.DisplayName
	}
	switch {
	case strings.HasPrefix(strings.ToLower(it.Title), strings.ToLower("RT @"+p.AuthorUsername+" (by @"+profile.Username+"):")):
		rec.Type = domain.Repost
	case !own:
		return rec, invalid("RSS 作者与账号不一致")
	case strings.HasPrefix(it.Title, "R to @"):
		rec.Type = domain.Reply
	case p.QuotedPost != nil:
		rec.Type = domain.Quote
	default:
		rec.Type = domain.Original
	}
	rec.Post = p
	return rec, nil
}

// FetchPost 只提取单帖页中的目标帖子，忽略上下文和其他用户的回复。
func (c *Client) FetchPost(ctx context.Context, id string) (domain.Post, error) {
	if !numeric.MatchString(id) {
		return domain.Post{}, domain.ErrInvalidArgument
	}
	data, err := c.http.Get(ctx, "/i/status/"+id, nil)
	if err != nil {
		return domain.Post{}, err
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return domain.Post{}, invalid("单帖页解析失败")
	}
	main := class(doc, "main-tweet")
	p, err := linkedPost(attr(tag(class(main, "tweet-date"), "a"), "href"))
	if err != nil || p.ID != id {
		return domain.Post{}, invalid("单帖页缺少目标帖子")
	}
	if p.PublishedAt.IsZero() {
		p.PublishedAt, err = time.Parse("Jan 2, 2006 · 3:04 PM MST", text(class(main, "tweet-published")))
		if err != nil {
			return domain.Post{}, invalid("单帖时间无效")
		}
	}
	var buf bytes.Buffer
	if err = html.Render(&buf, main); err != nil {
		return domain.Post{}, err
	}
	p.RawJSON = raw("html", buf.String())
	if block := class(main, "quote"); block != nil {
		block.Parent.RemoveChild(block)
		if link := class(block, "quote-link"); link != nil {
			q, err := linkedPost(attr(link, "href"))
			if err != nil || q.PublishedAt.IsZero() {
				return domain.Post{}, invalid("单帖引用无效")
			}
			q.AuthorName = text(class(block, "fullname"))
			q.Content = bodyText(class(block, "quote-text"))
			q.Media = media(block, false)
			q.ContentIncomplete = articlePath(block) != ""
			q.RawJSON = p.RawJSON
			p.QuotedPost = &q
		}
	}
	p.AuthorName = text(class(main, "fullname"))
	p.Content = bodyText(class(main, "tweet-content"))
	p.Media = media(main, false)
	if before := class(doc, "before-tweet"); before != nil {
		for n := range before.Descendants() {
			if hasClass(n, "tweet-link") {
				if parent, err := linkedPost(attr(n, "href")); err == nil {
					p.ReplyToPostID = parent.ID
				}
			}
		}
	}
	if path := articlePath(main); path != "" {
		if err := c.readArticle(ctx, path, &p); err != nil {
			return domain.Post{}, err
		}
	}
	if p.Content == "" && len(p.Media) == 0 && p.QuotedPost == nil {
		return domain.Post{}, invalid("单帖没有可用内容")
	}
	// 嵌入信息只用于补充身份，缺失或不匹配时仍保留已验证的单帖正文。
	p.AuthorID, _ = c.postAuthorID(ctx, p)
	if ctx.Err() != nil {
		return domain.Post{}, ctx.Err()
	}
	return p, nil
}

var articleLink = regexp.MustCompile("^/[A-Za-z0-9_]{1,15}/article/[0-9]+$")

func articlePath(root *html.Node) string {
	for n := range root.Descendants() {
		if n.Type != html.ElementNode || n.Data != "a" {
			continue
		}
		if u, err := url.Parse(attr(n, "href")); err == nil && articleLink.MatchString(u.Path) {
			return u.Path
		}
	}
	return ""
}

func (c *Client) readArticle(ctx context.Context, path string, p *domain.Post) error {
	data, err := c.http.Get(ctx, path, nil)
	if err != nil {
		return err
	}
	doc, err := html.Parse(bytes.NewReader(data))
	if err != nil {
		return invalid("文章解析失败")
	}
	note := class(doc, "note")
	article := tag(note, "article")
	if article == nil || tag(article, "p") == nil {
		return invalid("文章正文缺失")
	}
	if author := class(article, "author"); author != nil {
		author.Parent.RemoveChild(author)
	}
	body := bodyText(article)
	if body == "" {
		return invalid("文章正文为空")
	}
	p.FullArticle = true
	p.Content = strings.TrimSpace(p.Content + "\n\n" + body)
	if cover := attr(class(note, "cover"), "src"); strings.HasPrefix(cover, "https://") {
		p.Media = append(p.Media, domain.MediaItem{Type: "photo", URL: cover})
	}
	return nil
}
