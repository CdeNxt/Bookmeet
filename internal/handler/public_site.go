package handler

// BookMeet's public pages: the homepage, /privacy and /terms. Google's and Zoom's reviewers
// read them signed out, so they are rendered here in full: no script, no cookie, nothing
// loaded from another site. They belong to the service, not to an account, and read no
// database.
//
// The legal wording in legal/*.md is the owner-approved text, word for word. Change it only
// with the owner's yes.

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/calnode/calnode/internal/i18n"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

//go:embed templates/site.html
var siteTmplSrc string

//go:embed templates/site.css
var siteCSS string

//go:embed assets/bookmeet-logo.svg
var siteLogoSVG string

//go:embed legal/privacy.md
var privacyMarkdown string

//go:embed legal/terms.md
var termsMarkdown string

// legalUpdated is what "Last updated:" says on both legal pages.
// Before a production release, set it to that day, written like "8 December 2026".
const legalUpdated = "(date set at release)"

var siteTmpl = template.Must(template.Must(template.New("site").Funcs(template.FuncMap{
	"supportedLocales": i18n.SupportedLocales,
}).Parse(sharedPartialsSrc)).Parse(siteTmplSrc))

// The stylesheet is written into each page, and the policy allows exactly it by its hash.
// The whole element is inserted as it is, so that the template cannot rewrite what was
// hashed.
var (
	siteStyle = template.HTML("<style>" + siteCSS + "</style>") // #nosec G203 -- our own embedded stylesheet
	siteCSP   = func() string {
		sum := sha256.Sum256([]byte(siteCSS))
		return "default-src 'self'; style-src 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) +
			"'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"
	}()
)

// siteLogo is the wordmark from branding/logos, drawn in the text colour: black on a light
// page, white on a dark one. The drawing is cropped to its edges; the page gives it room.
var siteLogo = template.HTML(strings.NewReplacer( // #nosec G203 -- our own embedded drawing
	`viewBox="0 0 700 190" width="1400" height="380"`, `viewBox="25 54 636 80" class="logo" role="img" aria-label="BookMeet"`,
	`<title>BookMeet black logo</title>`, "",
	`"#000000"`, `"currentColor"`,
).Replace(siteLogoSVG))

// legalRenderer is the booking pages' Markdown renderer (mdRenderer) with what a legal
// document also needs: the table, an id on every heading and clickable addresses.
var legalRenderer = goldmark.New(
	goldmark.WithExtensions(extension.Strikethrough, extension.Table, extension.Linkify),
	goldmark.WithParserOptions(
		parser.WithAutoHeadingID(),
		parser.WithASTTransformers(util.Prioritized(legalPageTransform{}, 500)),
	),
	goldmark.WithRendererOptions(html.WithHardWraps()),
)

// legalPageTransform changes how the text is shown, never what it says: links to our own
// site stay on whichever host is serving, and each table cell carries its column's name for
// the stacked layout on a phone.
type legalPageTransform struct{}

func (legalPageTransform) Transform(doc *ast.Document, reader text.Reader, _ parser.Context) {
	source := reader.Source()
	var columns []string
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch node := n.(type) {
		case *ast.Link:
			if rest, ok := bytes.CutPrefix(node.Destination, []byte("https://bookmeet.date/")); ok {
				node.Destination = append([]byte("/"), rest...)
			}
		case *extast.TableHeader:
			columns = columns[:0]
			for cell := node.FirstChild(); cell != nil; cell = cell.NextSibling() {
				columns = append(columns, nodeText(cell, source))
			}
		case *extast.TableRow:
			i := 0
			for cell := node.FirstChild(); cell != nil && i < len(columns); cell = cell.NextSibling() {
				cell.SetAttributeString("data-label", []byte(columns[i]))
				i++
			}
		}
		return ast.WalkContinue, nil
	})
}

// nodeText is the plain words inside a node.
func nodeText(n ast.Node, source []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(child ast.Node, entering bool) (ast.WalkStatus, error) {
		if t, ok := child.(*ast.Text); ok && entering {
			b.Write(t.Segment.Value(source))
		}
		return ast.WalkContinue, nil
	})
	return strings.TrimSpace(b.String())
}

// renderLegal turns one approved text into HTML, filling in the date line. It runs once, at
// start-up, on text built into the program.
func renderLegal(src string) template.HTML {
	src = strings.Replace(src, "`[date of publication]`", legalUpdated, 1)
	var buf bytes.Buffer
	if err := legalRenderer.Convert([]byte(src), &buf); err != nil {
		panic("legal page: " + err.Error())
	}
	return template.HTML(buf.String()) // #nosec G203 -- goldmark without html.WithUnsafe(), over our own embedded text
}

var (
	privacyHTML = renderLegal(privacyMarkdown)
	termsHTML   = renderLegal(termsMarkdown)
)

type sitePage struct {
	Path        string
	Title       string
	Description string
	Style       template.HTML
	Logo        template.HTML
	Legal       template.HTML // empty on the homepage
	Year        int
}

// HomePage answers GET /. It is the same page for everyone, signed in or not.
func (h *Handler) HomePage(w http.ResponseWriter, r *http.Request) {
	h.writeSitePage(w, sitePage{
		Path:  "/",
		Title: "BookMeet",
		Description: "Connect BookMeet to Claude, say who it's for and when, then tap to create the link. " +
			"Your guest picks one of your times, and it goes straight onto your calendar.",
	})
}

// PrivacyPage answers GET /privacy.
func (h *Handler) PrivacyPage(w http.ResponseWriter, r *http.Request) {
	h.writeSitePage(w, sitePage{Path: "/privacy", Title: "Privacy at BookMeet", Legal: privacyHTML})
}

// TermsPage answers GET /terms.
func (h *Handler) TermsPage(w http.ResponseWriter, r *http.Request) {
	h.writeSitePage(w, sitePage{Path: "/terms", Title: "BookMeet terms of service", Legal: termsHTML})
}

func (h *Handler) writeSitePage(w http.ResponseWriter, page sitePage) {
	page.Style, page.Logo, page.Year = siteStyle, siteLogo, time.Now().Year()
	var buf bytes.Buffer
	if err := siteTmpl.Execute(&buf, page); err != nil {
		h.logger.Error("public page: render", "path", page.Path, "error", err)
		http.Error(w, "this page could not be shown", http.StatusInternalServerError)
		return
	}
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Content-Length", strconv.Itoa(buf.Len())) // so that HEAD says the same as GET
	header.Set("Cache-Control", "public, max-age=300")
	header.Set("Content-Security-Policy", siteCSP)
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(buf.Bytes())
}
