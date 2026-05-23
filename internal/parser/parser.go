// Package parser extracts structured content from raw HTML pages.
package parser

import (
	"context"
	"fmt"
	"strings"

	"golang.org/x/net/html"

	"github.com/web-crawler/internal/model"
)

// HTMLParser implements model.Parser using the x/net/html streaming tokenizer.
// It wraps all parsing in a recover() so malformed HTML never crashes a worker.
type HTMLParser struct{}

// New returns an HTMLParser.
func New() *HTMLParser { return &HTMLParser{} }

// Parse extracts title, raw href links, and body text from p.Body.
// It returns a partial result even when an error occurs (e.g. malformed HTML).
func (p *HTMLParser) Parse(_ context.Context, page *model.Page) (pp *model.ParsedPage, err error) {
	pp = &model.ParsedPage{URL: page.URL}

	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("parser panic: %v", r)
		}
	}()

	tokenizer := html.NewTokenizer(strings.NewReader(string(page.Body)))
	var inTitle bool
	var inBody bool

	for {
		tt := tokenizer.Next()
		switch tt {
		case html.ErrorToken:
			// End of document (or genuine parse error) — return what we have.
			return pp, err

		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := tokenizer.TagName()
			tagName := string(name)

			switch tagName {
			case "title":
				inTitle = true
			case "body":
				inBody = true
			case "a":
				if hasAttr {
					for {
						k, v, more := tokenizer.TagAttr()
						if string(k) == "href" && len(v) > 0 {
							href := strings.TrimSpace(string(v))
							// Skip fragment-only and non-navigational hrefs
							if href != "" && !strings.HasPrefix(href, "#") && !strings.HasPrefix(href, "javascript:") && !strings.HasPrefix(href, "mailto:") {
								pp.Links = append(pp.Links, href)
							}
						}
						if !more {
							break
						}
					}
				}
			}

		case html.EndTagToken:
			name, _ := tokenizer.TagName()
			switch string(name) {
			case "title":
				inTitle = false
			}

		case html.TextToken:
			text := strings.TrimSpace(string(tokenizer.Text()))
			if text == "" {
				continue
			}
			if inTitle && pp.Title == "" {
				pp.Title = text
			}
			if inBody {
				pp.BodyText += text + " "
			}
		}
	}
}
