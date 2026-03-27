package main

import (
	"archive/zip"
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/charset"
)

type PageResult struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	SelectorID  string `json:"selector_id"`
	ContentHTML string `json:"content_html"`
}

type MenuItem struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

type CrawlResult struct {
	StartURL      string       `json:"start_url"`
	SelectorID    string       `json:"selector_id"`
	MenuSelector  string       `json:"menu_selector,omitempty"`
	CrawledAt     string       `json:"crawled_at"`
	PagesVisited  int          `json:"pages_visited"`
	PagesMatched  int          `json:"pages_matched"`
	Menu          []MenuItem   `json:"menu,omitempty"`
	Pages         []PageResult `json:"pages"`
	SkippedNoID   []string     `json:"skipped_no_id"`
	SkippedErrors []string     `json:"skipped_errors"`
}

func main() {
	startURL := flag.String("url", "", "Start URL to crawl, e.g. https://example.com")
	selector := flag.String("selector", "", "ID selector to extract, e.g. #content or content")
	menuSelector := flag.String("menu-selector", "", "Optional ID selector for menu/nav container to seed crawl, e.g. #nav or nav")
	maxPages := flag.Int("max-pages", 100, "Maximum number of pages to crawl")
	outPath := flag.String("out", "output/pages.json", "Output JSON file path")
	elementorDir := flag.String("elementor-dir", "", "Optional directory to export Elementor template JSON files (one per page)")
	elementorZip := flag.String("elementor-zip", "", "Optional ZIP path to bundle exported Elementor template JSON files")
	timeoutSeconds := flag.Int("timeout", 15, "HTTP timeout in seconds")
	flag.Parse()

	if *startURL == "" || *selector == "" {
		flag.Usage()
		os.Exit(1)
	}

	selectorID := normalizeSelectorID(*selector)
	if selectorID == "" {
		log.Fatalf("invalid selector %q: expected id selector like #content", *selector)
	}

	menuSelectorID := ""
	if strings.TrimSpace(*menuSelector) != "" {
		menuSelectorID = normalizeSelectorID(*menuSelector)
		if menuSelectorID == "" {
			log.Fatalf("invalid menu selector %q: expected id selector like #nav", *menuSelector)
		}
	}

	startParsed, err := url.Parse(*startURL)
	if err != nil || startParsed.Scheme == "" || startParsed.Host == "" {
		log.Fatalf("invalid start url %q", *startURL)
	}

	client := &http.Client{
		Timeout: time.Duration(*timeoutSeconds) * time.Second,
	}

	result := crawlSite(client, startParsed, selectorID, menuSelectorID, *maxPages)
	if err := writeResult(*outPath, result); err != nil {
		log.Fatalf("failed writing output: %v", err)
	}
	exportedTemplateFiles := []string{}
	if strings.TrimSpace(*elementorDir) != "" {
		var err error
		exportedTemplateFiles, err = writeElementorTemplates(*elementorDir, result.Pages)
		if err != nil {
			log.Fatalf("failed writing elementor templates: %v", err)
		}
	}
	if strings.TrimSpace(*elementorZip) != "" {
		if len(exportedTemplateFiles) == 0 {
			log.Fatalf("cannot create elementor zip without exported templates, set -elementor-dir as well")
		}
		if err := zipFiles(*elementorZip, exportedTemplateFiles); err != nil {
			log.Fatalf("failed writing elementor zip: %v", err)
		}
	}

	fmt.Printf("Crawl finished\n")
	fmt.Printf("Visited pages: %d\n", result.PagesVisited)
	fmt.Printf("Pages with selector #%s: %d\n", selectorID, result.PagesMatched)
	if menuSelectorID != "" {
		fmt.Printf("Menu items found (#%s): %d\n", menuSelectorID, len(result.Menu))
	}
	fmt.Printf("Output file: %s\n", *outPath)
	if strings.TrimSpace(*elementorDir) != "" {
		fmt.Printf("Elementor templates dir: %s\n", *elementorDir)
	}
	if strings.TrimSpace(*elementorZip) != "" {
		fmt.Printf("Elementor templates zip: %s\n", *elementorZip)
	}
}

func crawlSite(client *http.Client, start *url.URL, selectorID string, menuSelectorID string, maxPages int) CrawlResult {
	queue := []string{normalizeURL(start)}
	seen := map[string]bool{}
	visited := map[string]bool{}
	crawledCount := 0

	pages := make([]PageResult, 0, maxPages)
	skippedNoID := []string{}
	skippedErrors := []string{}
	menu := []MenuItem{}

	// If the site’s primary navigation is in a menu container (common in legacy HTML),
	// seed the crawl with its menu links from the start page.
	if menuSelectorID != "" {
		doc, finalURL, err := fetchHTML(client, queue[0])
		if err != nil {
			skippedErrors = append(skippedErrors, fmt.Sprintf("%s (%v)", queue[0], err))
		} else {
			menu = extractMenu(doc, start, finalURL, menuSelectorID)
			for _, mi := range menu {
				if mi.URL != "" && !seen[mi.URL] {
					queue = append(queue, mi.URL)
					seen[mi.URL] = true
				}
			}
		}
	}

	for len(queue) > 0 && crawledCount < maxPages {
		current := queue[0]
		queue = queue[1:]

		if seen[current] {
			continue
		}
		seen[current] = true

		doc, finalURL, err := fetchHTML(client, current)
		if err != nil {
			skippedErrors = append(skippedErrors, fmt.Sprintf("%s (%v)", current, err))
			continue
		}
		// Count only pages with successful HTML fetch as crawled/visited.
		visited[finalURL] = true
		crawledCount++

		title := extractTitle(doc)
		node := findNodeByID(doc, selectorID)
		if node != nil {
			content := renderInnerHTML(node)
			pages = append(pages, PageResult{
				URL:         finalURL,
				Title:       title,
				SelectorID:  selectorID,
				ContentHTML: content,
			})
		} else {
			skippedNoID = append(skippedNoID, finalURL)
		}

		links := extractLinks(doc, start, finalURL)
		for _, l := range links {
			if !seen[l] {
				queue = append(queue, l)
			}
		}
	}

	return CrawlResult{
		StartURL:      start.String(),
		SelectorID:    selectorID,
		MenuSelector:  menuSelectorID,
		CrawledAt:     time.Now().Format(time.RFC3339),
		PagesVisited:  crawledCount,
		PagesMatched:  len(pages),
		Menu:          menu,
		Pages:         pages,
		SkippedNoID:   dedupeStrings(skippedNoID),
		SkippedErrors: dedupeStrings(skippedErrors),
	}
}

func fetchHTML(client *http.Client, rawURL string) (*html.Node, string, error) {
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "HTML2ElementorCrawler/0.1")

	resp, err := client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("http status %d", resp.StatusCode)
	}

	contentType := strings.ToLower(resp.Header.Get("Content-Type"))
	if !strings.Contains(contentType, "text/html") && !strings.Contains(contentType, "application/xhtml+xml") {
		return nil, "", fmt.Errorf("non-html content-type: %s", contentType)
	}

	// Decode legacy charsets (e.g. ISO-8859-1/Windows-1252) to UTF-8
	// before parsing so umlauts/special chars are preserved.
	decoded, err := decodeToUTF8(resp.Body, contentType)
	if err != nil {
		return nil, "", err
	}

	doc, err := html.Parse(decoded)
	if err != nil {
		return nil, "", err
	}

	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = normalizeURL(resp.Request.URL)
	}
	return doc, finalURL, nil
}

func decodeToUTF8(r io.Reader, contentType string) (io.Reader, error) {
	br := bufio.NewReader(r)
	peek, err := br.Peek(1024)
	if err != nil && err != io.EOF {
		return nil, err
	}
	enc, _, _ := charset.DetermineEncoding(peek, contentType)
	return enc.NewDecoder().Reader(br), nil
}

func extractTitle(doc *html.Node) string {
	var title string
	var walker func(*html.Node)
	walker = func(n *html.Node) {
		if title != "" || n == nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "title" && n.FirstChild != nil {
			title = strings.TrimSpace(n.FirstChild.Data)
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walker(c)
		}
	}
	walker(doc)
	return title
}

func findNodeByID(doc *html.Node, id string) *html.Node {
	var result *html.Node
	var walker func(*html.Node)
	walker = func(n *html.Node) {
		if n == nil || result != nil {
			return
		}
		if n.Type == html.ElementNode {
			for _, a := range n.Attr {
				if a.Key == "id" && a.Val == id {
					result = n
					return
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walker(c)
		}
	}
	walker(doc)
	return result
}

func renderInnerHTML(node *html.Node) string {
	var b strings.Builder
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		_ = html.Render(&b, c)
	}
	return strings.TrimSpace(b.String())
}

func extractLinks(doc *html.Node, start *url.URL, currentURL string) []string {
	currentParsed, err := url.Parse(currentURL)
	if err != nil {
		return nil
	}

	links := []string{}
	var walker func(*html.Node)
	walker = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "a" {
			for _, a := range n.Attr {
				if a.Key != "href" || strings.TrimSpace(a.Val) == "" {
					continue
				}
				u, err := url.Parse(strings.TrimSpace(a.Val))
				if err != nil {
					continue
				}
				resolved := currentParsed.ResolveReference(u)
				if !isCrawlableURL(start, resolved) {
					continue
				}
				links = append(links, normalizeURL(resolved))
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walker(c)
		}
	}

	walker(doc)
	return dedupeStrings(links)
}

func extractMenu(doc *html.Node, start *url.URL, currentURL string, menuSelectorID string) []MenuItem {
	menuNode := findNodeByID(doc, menuSelectorID)
	if menuNode == nil {
		return nil
	}

	currentParsed, err := url.Parse(currentURL)
	if err != nil {
		return nil
	}

	items := []MenuItem{}
	var walker func(*html.Node)
	walker = func(n *html.Node) {
		if n == nil {
			return
		}
		if n.Type == html.ElementNode && n.Data == "a" {
			href := ""
			for _, a := range n.Attr {
				if a.Key == "href" {
					href = strings.TrimSpace(a.Val)
					break
				}
			}
			if href != "" {
				u, err := url.Parse(href)
				if err == nil {
					resolved := currentParsed.ResolveReference(u)
					if isCrawlableURL(start, resolved) {
						items = append(items, MenuItem{
							Text: strings.TrimSpace(extractText(n)),
							URL:  normalizeURL(resolved),
						})
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walker(c)
		}
	}

	walker(menuNode)
	return dedupeMenuItems(items)
}

func extractText(n *html.Node) string {
	var b strings.Builder
	var walk func(*html.Node)
	walk = func(x *html.Node) {
		if x == nil {
			return
		}
		if x.Type == html.TextNode {
			b.WriteString(x.Data)
			b.WriteString(" ")
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func dedupeMenuItems(in []MenuItem) []MenuItem {
	seen := map[string]bool{}
	out := make([]MenuItem, 0, len(in))
	for _, it := range in {
		key := it.URL + "|" + it.Text
		if it.URL == "" {
			continue
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, it)
		}
	}
	return out
}

func isCrawlableURL(start, u *url.URL) bool {
	if u == nil {
		return false
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return false
	}
	if !sameSiteHost(start.Host, u.Host) {
		return false
	}
	path := strings.ToLower(u.Path)
	disallowed := []string{
		".jpg", ".jpeg", ".png", ".gif", ".svg", ".webp", ".pdf", ".zip",
		".css", ".js", ".xml", ".json", ".mp4", ".mp3", ".woff", ".woff2",
	}
	for _, ext := range disallowed {
		if strings.HasSuffix(path, ext) {
			return false
		}
	}
	return true
}

func sameSiteHost(a, b string) bool {
	// Treat cometech.de and www.cometech.de as same site.
	na := strings.TrimPrefix(strings.ToLower(a), "www.")
	nb := strings.TrimPrefix(strings.ToLower(b), "www.")
	return na == nb
}

func normalizeURL(u *url.URL) string {
	cp := *u
	cp.Fragment = ""
	if cp.Path == "" {
		cp.Path = "/"
	}
	return cp.String()
}

func normalizeSelectorID(selector string) string {
	s := strings.TrimSpace(selector)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "#")
	if s == "" || strings.ContainsAny(s, " .[]:>") {
		return ""
	}
	return s
}

func writeResult(path string, result CrawlResult) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()

	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(result)
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

type elementorTemplate struct {
	Title       string             `json:"title"`
	Type        string             `json:"type"`
	Version     string             `json:"version"`
	PageSettings map[string]any    `json:"page_settings"`
	Content     []elementorElement `json:"content"`
}

type elementorElement struct {
	ID       string                 `json:"id"`
	ElType   string                 `json:"elType"`
	Settings map[string]any         `json:"settings"`
	Elements []elementorElement     `json:"elements,omitempty"`
	WidgetType string               `json:"widgetType,omitempty"`
}

func writeElementorTemplates(dir string, pages []PageResult) ([]string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	files := make([]string, 0, len(pages))
	for i, p := range pages {
		tpl := buildElementorTemplate(p, i+1)
		name := sanitizeFileName(templateTitleForPage(p, i+1)) + ".json"
		out := filepath.Join(dir, name)

		f, err := os.Create(out)
		if err != nil {
			return nil, err
		}
		enc := json.NewEncoder(f)
		enc.SetIndent("", "  ")
		if err := enc.Encode(tpl); err != nil {
			_ = f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		files = append(files, out)
	}
	return files, nil
}

func buildElementorTemplate(p PageResult, index int) elementorTemplate {
	title := templateTitleForPage(p, index)
	widgets := htmlToElementorWidgets(p.ContentHTML, index)
	if len(widgets) == 0 {
		widgets = []elementorElement{
			{
				ID:         elementID(index, 3),
				ElType:     "widget",
				WidgetType: "text-editor",
				Settings:   map[string]any{"editor": ""},
			},
		}
	}
	return elementorTemplate{
		Title:        title,
		Type:         "page",
		Version:      "0.4",
		PageSettings: map[string]any{},
		Content: []elementorElement{
			{
				ID:       elementID(index, 1),
				ElType:   "section",
				Settings: map[string]any{},
				Elements: []elementorElement{
					{
						ID:       elementID(index, 2),
						ElType:   "column",
						Settings: map[string]any{"_column_size": 100, "_inline_size": nil},
						Elements: widgets,
					},
				},
			},
		},
	}
}

func templateTitleForPage(p PageResult, index int) string {
	if strings.TrimSpace(p.Title) != "" {
		return p.Title
	}
	u, err := url.Parse(p.URL)
	if err == nil {
		path := strings.Trim(u.Path, "/")
		if path != "" {
			return path
		}
	}
	return "page-" + strconv.Itoa(index)
}

func sanitizeFileName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "template"
	}
	invalid := regexp.MustCompile(`[^a-z0-9._-]+`)
	s = invalid.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-.")
	if s == "" {
		return "template"
	}
	return s
}

func elementID(pageIndex int, elemIndex int) string {
	// Simple deterministic 8-char hex-ish ID format Elementor accepts.
	return fmt.Sprintf("%08x", pageIndex*100+elemIndex)
}

func htmlToElementorWidgets(contentHTML string, pageIndex int) []elementorElement {
	container := &html.Node{Type: html.ElementNode, Data: "div"}
	nodes, err := html.ParseFragment(strings.NewReader(contentHTML), container)
	if err != nil {
		return []elementorElement{
			{
				ID:         elementID(pageIndex, 3001),
				ElType:     "widget",
				WidgetType: "text-editor",
				Settings:   map[string]any{"editor": contentHTML},
			},
		}
	}

	widgets := []elementorElement{}
	seq := 3000
	var addNode func(*html.Node)
	addNode = func(n *html.Node) {
		if n == nil {
			return
		}

		if n.Type == html.TextNode {
			txt := strings.TrimSpace(n.Data)
			if txt != "" {
				seq++
				widgets = append(widgets, elementorElement{
					ID:         elementID(pageIndex, seq),
					ElType:     "widget",
					WidgetType: "text-editor",
					Settings:   map[string]any{"editor": txt},
				})
			}
			return
		}

		if n.Type != html.ElementNode {
			return
		}

		tag := strings.ToLower(n.Data)
		switch tag {
		case "script", "style", "noscript":
			return
		case "h1", "h2", "h3", "h4", "h5", "h6":
			seq++
			widgets = append(widgets, elementorElement{
				ID:         elementID(pageIndex, seq),
				ElType:     "widget",
				WidgetType: "heading",
				Settings: map[string]any{
					"title": extractText(n),
					"size":  tag,
				},
			})
			return
		case "img":
			src := attr(n, "src")
			if strings.TrimSpace(src) == "" {
				return
			}
			seq++
			widgets = append(widgets, elementorElement{
				ID:         elementID(pageIndex, seq),
				ElType:     "widget",
				WidgetType: "image",
				Settings: map[string]any{
					"image": map[string]any{
						"url": src,
						"id":  0,
					},
					"caption_source": "none",
				},
			})
			return
		case "hr":
			seq++
			widgets = append(widgets, elementorElement{
				ID:         elementID(pageIndex, seq),
				ElType:     "widget",
				WidgetType: "spacer",
				Settings: map[string]any{
					"space": map[string]any{"size": 20, "unit": "px"},
				},
			})
			return
		case "a":
			// Standalone links become button widgets.
			if hasElementChildren(n) {
				seq++
				widgets = append(widgets, elementorElement{
					ID:         elementID(pageIndex, seq),
					ElType:     "widget",
					WidgetType: "text-editor",
					Settings:   map[string]any{"editor": renderOuterHTML(n)},
				})
				return
			}
			seq++
			widgets = append(widgets, elementorElement{
				ID:         elementID(pageIndex, seq),
				ElType:     "widget",
				WidgetType: "button",
				Settings: map[string]any{
					"text": extractText(n),
					"link": map[string]any{
						"url": attr(n, "href"),
					},
				},
			})
			return
		case "div", "section", "article":
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				addNode(c)
			}
			return
		case "p", "ul", "ol", "table", "blockquote":
			seq++
			widgets = append(widgets, elementorElement{
				ID:         elementID(pageIndex, seq),
				ElType:     "widget",
				WidgetType: "text-editor",
				Settings:   map[string]any{"editor": renderOuterHTML(n)},
			})
			return
		case "br":
			return
		default:
			// Unknown block: keep walking children to produce simpler widgets.
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				addNode(c)
			}
			return
		}
	}

	for _, n := range nodes {
		addNode(n)
	}
	return widgets
}

func renderOuterHTML(node *html.Node) string {
	var b strings.Builder
	_ = html.Render(&b, node)
	return strings.TrimSpace(b.String())
}

func attr(node *html.Node, key string) string {
	for _, a := range node.Attr {
		if strings.EqualFold(a.Key, key) {
			return strings.TrimSpace(a.Val)
		}
	}
	return ""
}

func hasElementChildren(node *html.Node) bool {
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode {
			return true
		}
	}
	return false
}

func zipFiles(zipPath string, files []string) error {
	if err := os.MkdirAll(filepath.Dir(zipPath), 0o755); err != nil {
		return err
	}

	outFile, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	zw := zip.NewWriter(outFile)
	defer zw.Close()

	for _, filePath := range files {
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		w, err := zw.Create(filepath.Base(filePath))
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
	}

	return nil
}
