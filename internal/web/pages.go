package web

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"terva.sh/lampi/internal/catalog"
	"terva.sh/lampi/internal/config"
	"terva.sh/lampi/internal/profiledoctor"
	"terva.sh/lampi/internal/protocol"
	"terva.sh/lampi/internal/recall"
	"terva.sh/lampi/internal/webauth"
)

//go:embed templates/*.html assets/*
var files embed.FS
var pages = template.Must(template.New("page").Funcs(template.FuncMap{
	"sliceHarnesses": func() []string {
		return []string{"terva", "claude", "codex", "opencode", "cursor", "cursor-cli", "grok"}
	},
	"nameTable": func(title, label string, rows []nameRow) nameTableView {
		return nameTableView{Title: title, Label: label, Rows: rows}
	},
	"sliceStates":     func() []string { return []string{"pending", "failed", "ready", "unknown"} },
	"sliceEventTypes": func() []string { return recall.EventTypes },
	"sliceActors":     func() []string { return recall.Actors },
	"short": func(s string) string {
		if len(s) > 14 {
			return s[:10] + "…"
		}
		return s
	},
	"human": func(n int64) string {
		s := fmt.Sprint(n)
		for i := len(s) - 3; i > 0; i -= 3 {
			s = s[:i] + "," + s[i:]
		}
		return s
	},
	"profileURL": profileURL,
	"has":        slices.Contains[[]string],
	"projectKey": func(p protocol.InventoryProject) string {
		if k, ok := catalog.ProjectKeyOf(p); ok {
			return k.String()
		}
		return ""
	},
	"reviewTab": func(f reviewFilter, hidden bool) string {
		f.Hidden = hidden
		return f.URL()
	},
	"reviewTable": func(v reviewView, rows []reviewRow, caption string, allow bool) reviewTableView {
		return reviewTableView{View: v, Rows: rows, Caption: caption, Allow: allow}
	},
	"ruleKinds":    func() []ruleKind { return ruleKinds },
	"ruleCondView": newRuleCondView,
	"ruleCond":     func() ruleCond { return ruleCond{} },
	"reviewGroupView": func(v reviewView, g reviewGroup) reviewGroupView {
		return reviewGroupView{View: v, Group: g}
	},
	"deviceURL":     deviceURL,
	"allowable":     allowable,
	"denied":        func(reason string) bool { return reason == config.RefusedByDeny },
	"ruleText":      ruleText,
	"ownerOf":       profiledoctor.OwnerOf,
	"parentOf":      profiledoctor.ParentOf,
	"sessionURL":    func(uid string) string { return "/sessions/" + url.PathEscape(uid) },
	"unknownKind":   unknownKind,
	"transcriptURL": func(uid string) string { return "/sessions/" + url.PathEscape(uid) + "/transcript" },
	"rawURL":        func(uid string) string { return rawPath(url.PathEscape(uid)) },
	"rawFileURL":    func(uid, digest string) string { return rawPath(url.PathEscape(uid)) + "/" + url.PathEscape(digest) },
	"fromURL": func(uid string, from int64) string {
		return "/sessions/" + url.PathEscape(uid) + "/transcript?from=" + strconv.FormatInt(from, 10)
	},
	"cursorURL": func(uid, cursor string) string {
		return "/sessions/" + url.PathEscape(uid) + "/transcript?cursor=" + url.QueryEscape(cursor)
	},
	"excerptURL": func(uid string, gen, from int64, count int) string {
		return "/sessions/" + url.PathEscape(uid) + "/excerpt?gen=" + strconv.FormatInt(gen, 10) + "&from=" + strconv.FormatInt(from, 10) + "&count=" + strconv.Itoa(count)
	},
	"str": func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	},
	"count": func(p *int) string {
		if p == nil {
			return "unknown"
		}
		return fmt.Sprint(*p)
	},
	"deref":           func(p *bool) bool { return p != nil && *p },
	"derefInt":        func(p *int64) int64 { return *p },
	"int64":           func(n int) int64 { return int64(n) },
	"sub":             func(a, b float64) float64 { return a - b },
	"signedBytes":     signedBytes,
	"bytes":           bytesIEC,
	"permille":        func(n int64) string { return fmt.Sprintf("%.1f%%", float64(n)/10) },
	"kib":             func(n int) string { return fmt.Sprintf("%d KiB", (n+1023)/1024) },
	"lifetimes":       func() []struct{ Value, Label string } { return codeLifetimes },
	"revokeURL":       func(id string) string { return adminRegistrationsPath + "/" + url.PathEscape(id) + "/revoke" },
	"resolutionLabel": resolutionLabel,
	"conflictURL":     conflictURL,
	"when":            when,
	"wideView":        func(view string) bool { return wideViews[view] },
	"machineListed": func(ms []machineOption, id string) bool {
		return slices.ContainsFunc(ms, func(m machineOption) bool { return m.ID == id })
	},
	"named": func(items any, names map[string]string) namedItems {
		return namedItems{Items: items, Names: names}
	},
	"wrapPath": wrapPath,
	"machineName": func(names map[string]string, id string) string {
		if n, ok := names[id]; ok {
			return n
		}
		if len(id) > 14 {
			return id[:10] + "…"
		}
		return id
	},
	"collectionURL": func(uid, kind string) string {
		return "/sessions/" + url.PathEscape(uid) + "?collection=" + url.QueryEscape(kind)
	},
}).ParseFS(files, "templates/*.html"))

type pageData struct {
	Title, View, Display, CSRF string
	Overview                   catalog.Overview
	Sessions                   catalog.Page[catalog.SessionSummary]
	Session                    catalog.SessionSummary
	// MachineNames names the machines the sessions and records tables
	// list, by machine ID.
	MachineNames map[string]string
	// Pickers are the sessions filters' choices.
	Pickers          sessionPickers
	Records          catalog.Page[catalog.Record]
	Filters          catalog.PageRequest
	Collection, AsOf string
	Poll             bool
	Pager            pagerView
	Transcript       recall.EventPage
	// TranscriptBlocks is Transcript's page grouped for display, with
	// runs of quiet unknown events folded (transcriptBlocks).
	TranscriptBlocks []transcriptBlock
	// Diagnosis is the transcript's findings panel.
	Diagnosis diagnosisView
	// Unavailable names why a transcript cannot be shown: a
	// normalization state, "missing", or "stale" for a link to a
	// generation that is no longer published.
	Unavailable string
	StaleGen    int64
	Target      int64
	HasTarget   bool
	Search      searchView
	Activity    activityView
	Ops         opsView
	// Usage is the overview's token panel, when the lake has a search
	// index to read it from.
	Usage usageView
	// UsagePage is the Usage page.
	UsagePage usagePageView
	// Operator shows the operator's navigation. Codes is the
	// registrations page.
	Operator bool
	// Admin shows the admin's links, such as raw artifacts. RawOn says
	// this lake serves them.
	Admin bool
	RawOn bool
	Raw   rawView
	// Conflicts is the Conflicts page, and a session's Conflicts tab.
	Conflicts conflictsView
	// Conflict is one conflict's page.
	Conflict conflictView
	// BaysOn says the admin's bays page is served: it writes audit lines,
	// so it needs the lake the registration routes have.
	BaysOn bool
	// ReadTokens is the admin's read token page.
	ReadTokens readTokensView
	// Bays is the admin's bays page, and SessionBays the bays a session
	// is in that the reader may read.
	Organize    organizeView
	Bays        baysView
	SessionBays []string
	Codes       codesView
	Devices     devicesView
	// Device is one device's page.
	Device   deviceView
	Profiles profilesView
	Profile  profileView
	// ProfileEdit is the operator's profile editor.
	ProfileEdit profileEditView
	// Review is the review queue's page, and Allow its confirm page.
	Review reviewView
	Allow  allowView
	// ReviewCount is how many projects need review, for the header;
	// -1 when unknown.
	ReviewCount int
	// Urgent names active devices whose agent matches an urgent
	// advisory. The overview and devices pages fill it.
	Urgent []string
}

// searchView is the search form and its results. Hits carry the
// snippet split around the match so the template marks it without
// building HTML.
type searchView struct {
	Enabled bool
	Asked   bool
	Invalid bool
	// TooBroad is a search a short term made run out of time.
	TooBroad bool
	// SessionBehind is a session search whose session is not indexed at
	// its published generation yet, so nothing in it is searchable.
	SessionBehind bool
	// Moved is a session search whose session was normalized again since
	// its cursor was read; Gone is one that names a session the viewer
	// cannot read.
	Moved, Gone bool
	// Session is the session the search is limited to, if any; its hits
	// come in transcript order. AllSessions is the same search without it.
	// Restart is the same search from its first page.
	Session, AllSessions, Restart string
	Form                          url.Values
	Hits                          []hitView
	// Terms says, after a search of several terms found nothing, which
	// terms match on their own.
	Terms []termView
	// Coverage is lake-wide, so only an admin is shown it.
	Coverage *recall.Coverage
}

// termView is one term of a search that found nothing, as written, and
// whether it matches on its own.
type termView struct {
	Written string
	Result  string
}

func termViews(checks []recall.TermCheck) []termView {
	out := make([]termView, len(checks))
	for i, c := range checks {
		w := c.Term
		if c.Phrase {
			w = `"` + w + `"`
		}
		if c.Excluded {
			w = "-" + w
		}
		var r string
		switch c.Status {
		case recall.TermMatches:
			r = "matches on its own"
		case recall.TermNoMatch:
			r = "no match on its own"
		case recall.TermExcluded:
			r = "excluded, not checked"
		case recall.TermShort:
			r = "too short to check alone"
		default:
			r = "could not be checked"
		}
		out[i] = termView{Written: w, Result: r}
	}
	return out
}

type hitView struct {
	recall.Hit
	Before, Match, After string
	// InSession links the same search limited to this hit's session,
	// in transcript order; empty when the search already is.
	InSession string
}

// sessionSearchURL is the search q describes, limited to session uid and
// starting from its first page.
func sessionSearchURL(q url.Values, uid string) string {
	v := url.Values{}
	for k, vals := range q {
		if k != "cursor" && k != "page" && len(vals) > 0 && vals[0] != "" {
			v.Set(k, vals[0])
		}
	}
	v.Set("session", uid)
	return "/search?" + v.Encode()
}

func splitHit(h recall.Hit) hitView {
	v := hitView{Hit: h, Before: h.Snippet}
	if h.MatchLen > 0 && h.MatchStart >= 0 && h.MatchStart+h.MatchLen <= len(h.Snippet) {
		v.Before = h.Snippet[:h.MatchStart]
		v.Match = h.Snippet[h.MatchStart : h.MatchStart+h.MatchLen]
		v.After = h.Snippet[h.MatchStart+h.MatchLen:]
	}
	return v
}

func (s *Server) pageRoutes(m *http.ServeMux) {
	for path, h := range map[string]http.HandlerFunc{"/{$}": s.homePage, "/sessions": s.sessionsPage, "/sessions/{uid}": s.detailPage, "/conflicts": s.conflictsPage, "/conflicts/{id}": s.conflictPage, "/sessions/{uid}/transcript": s.transcriptPage, "/search": s.searchPage, "/sessions/{uid}/excerpt": s.excerptPage, "/activity": s.activityPage, "/usage": s.usagePage, "/usage/errors": s.usagePage, "/usage/tools": s.usagePage, "/operations": s.operationsPage, "/devices": s.devicesPage, "/devices/{id}": s.devicePage, "/profiles": s.profilesPage, "/profiles/{name}": s.profilePage, reviewPath: s.reviewPage} {
		m.Handle("GET "+path, s.guardRead(h))
	}
	assets, _ := fs.Sub(files, "assets")
	static := http.FileServerFS(assets)
	m.Handle("GET /assets/", http.StripPrefix("/assets/", static))
	m.Handle("GET /favicon.ico", static)
	m.Handle("GET /apple-touch-icon.png", static)
}
func render(w http.ResponseWriter, r *http.Request, d pageData) {
	renderStatus(w, r, d, http.StatusOK)
}
func renderStatus(w http.ResponseWriter, r *http.Request, d pageData, status int) {
	id, csrf := webauth.Current(r)
	d.Display = id.Display
	d.CSRF = csrf
	d.Operator = id.Operator
	d.Admin = id.Admin
	d.ReviewCount = -1
	if s, ok := r.Context().Value(serverKey{}).(*Server); ok && (id.Viewer || id.Operator) {
		d.ReviewCount = s.reviewCount(r)
		d.RawOn = s.rawEnabled()
		d.BaysOn = s.reg != nil
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = pages.ExecuteTemplate(w, "layout", d)
}
func pageError(w http.ResponseWriter, r *http.Request, err error) { fail(w, r, err) }
func (s *Server) homePage(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) != 0 {
		pageError(w, r, catalog.ErrPage)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	overview, err := s.catalog.DashboardOverview(ctx, scopeOf(r))
	if err != nil {
		pageError(w, r, err)
		return
	}
	recent, err := s.catalog.DashboardSessions(ctx, scopeOf(r), catalog.PageRequest{Limit: 8})
	if err != nil {
		pageError(w, r, err)
		return
	}
	// The overview is where an urgent agent is seen first. Reading the
	// devices failing does not hide the rest of the page.
	var urgent []string
	if dv, err := s.readDevices(ctx, s.now()); err != nil {
		s.logError(r, "reading devices for the overview failed", err)
	} else {
		urgent = dv.Urgent
	}
	// The token totals come from the search index. A lake without one,
	// or an index that cannot be read, shows the rest of the page.
	var usage usageView
	if s.index != nil {
		if t, err := s.index.Totals(ctx, scopeOf(r)); err != nil {
			s.logError(r, "reading token totals for the overview failed", err)
		} else {
			usage = buildUsageView(t)
		}
	}
	render(w, r, pageData{Title: "Overview", View: "overview", Overview: overview, Sessions: recent, MachineNames: s.machineNames(ctx), AsOf: overview.AsOf, Poll: true, Urgent: urgent, Usage: usage})
}
func (s *Server) sessionsPage(w http.ResponseWriter, r *http.Request) {
	p, err := parsePage(r.URL.Query(), true, "")
	if err != nil {
		pageError(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardSessions(ctx, scopeOf(r), p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	nav, err := s.catalog.DashboardNavigation(ctx, scopeOf(r), "", "sessions", p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	render(w, r, pageData{Title: "Sessions", View: "sessions", Sessions: v, MachineNames: s.machineNames(ctx), Pickers: s.sessionPickers(r), Filters: p, AsOf: v.AsOf, Pager: pager(r, nav, nil, v.NextCursor), Poll: p.Cursor == ""})
}
func (s *Server) detailPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("collection")
	if kind == "" {
		kind = "artifacts"
	}
	if len(q["collection"]) > 1 {
		pageError(w, r, catalog.ErrPage)
		return
	}
	q.Del("collection")
	p, err := parsePage(q, false, kind)
	if err != nil {
		pageError(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	uid := r.PathValue("uid")
	summary, err := s.catalog.DashboardSession(ctx, scopeOf(r), uid)
	if err != nil {
		pageError(w, r, err)
		return
	}
	records, err := s.catalog.DashboardRecords(ctx, scopeOf(r), uid, kind, p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	bays, err := s.catalog.SessionBayNames(ctx, scopeOf(r), uid)
	if err != nil {
		pageError(w, r, err)
		return
	}
	d := pageData{Title: "Session details", View: "detail", Session: summary, SessionBays: bays, Records: records, MachineNames: s.machineNames(ctx), Filters: p, Collection: strings.Title(kind), AsOf: records.AsOf}
	nav, err := s.catalog.DashboardNavigation(ctx, scopeOf(r), uid, kind, p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	d.Pager = pager(r, nav, nil, records.NextCursor)
	if kind == "conflicts" {
		d.Conflicts = s.newConflictsView(ctx, records, p, *r.URL, uid)
	}
	render(w, r, d)
}
func (s *Server) conflictsPage(w http.ResponseWriter, r *http.Request) {
	p, err := parsePage(r.URL.Query(), false, "conflicts")
	if err != nil {
		pageError(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardRecords(ctx, scopeOf(r), "", "conflicts", p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	nav, err := s.catalog.DashboardNavigation(ctx, scopeOf(r), "", "conflicts", p)
	if err != nil {
		pageError(w, r, err)
		return
	}
	cv := s.newConflictsView(ctx, v, p, *r.URL, "")
	render(w, r, pageData{Title: "Conflicts", View: "conflicts", Records: v, MachineNames: cv.Names, Conflicts: cv, AsOf: v.AsOf, Pager: pager(r, nav, nil, v.NextCursor)})
}

// transcriptPage shows one page of a session's published events. at
// is a deep link target: the page starts a few events before it and
// marks it. A gen that is no longer published is reported, not
// replaced with whatever now sits at that position.
func (s *Server) transcriptPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req, err := parseEvents(q, "at")
	if err != nil {
		pageError(w, r, err)
		return
	}
	d := pageData{Title: "Transcript", View: "transcript"}
	if q.Has("at") {
		at, err := strconv.ParseInt(q.Get("at"), 10, 64)
		if err != nil || at < 0 || q.Has("cursor") {
			pageError(w, r, recall.ErrInvalid)
			return
		}
		d.Target, d.HasTarget = at, true
		if !q.Has("from") {
			req.From = max(0, at-targetLead)
		}
	}
	ctx, cancel := readContext(r)
	defer cancel()
	uid := r.PathValue("uid")
	d.Session, err = s.catalog.DashboardSession(ctx, scopeOf(r), uid)
	if errors.Is(err, sql.ErrNoRows) {
		// A link to a purged session, or one this lake never had.
		d.Unavailable = "gone"
		renderStatus(w, r, d, http.StatusNotFound)
		return
	}
	if err != nil {
		pageError(w, r, err)
		return
	}
	d.Transcript, err = s.events.Events(ctx, scopeOf(r), uid, req)
	var unavailable recall.UnavailableError
	switch {
	case err == nil:
		nav, err := s.events.EventNavigation(ctx, scopeOf(r), d.Transcript, req.Limit)
		if err != nil {
			pageError(w, r, err)
			return
		}
		d.Pager = pager(r, nav, &d.Transcript.Generation, d.Transcript.NextCursor)
		d.AsOf = d.Transcript.AsOf
		d.TranscriptBlocks = transcriptBlocks(d.Transcript.Items, d.Target, d.HasTarget)
		// Computed on request, not cached (TKT-01M61MZNR).
		d.Diagnosis = s.transcriptDiagnosis(ctx, r, uid, d.Transcript.Generation)
		render(w, r, d)
	case errors.As(err, &unavailable):
		d.Unavailable = unavailable.State
		renderStatus(w, r, d, http.StatusConflict)
	case errors.Is(err, recall.ErrGenerationChanged):
		d.Unavailable, d.StaleGen = "stale", req.Gen
		renderStatus(w, r, d, http.StatusConflict)
	default:
		pageError(w, r, err)
	}
}

// targetLead is how many events a deep link shows before its target.
const targetLead = 5

// searchPage is the GET search form and its results. An empty query
// shows the form only; it is not a way to list the corpus.
func (s *Server) searchPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	d := pageData{Title: "Search", View: "search"}
	d.Search.Enabled = s.index != nil
	d.Search.Form = q
	d.Filters.Harness = q.Get("harness")
	if !d.Search.Enabled {
		renderStatus(w, r, d, http.StatusServiceUnavailable)
		return
	}
	if scopeOf(r).All() {
		c := s.index.Coverage()
		d.Search.Coverage = &c
	}
	// Nothing filled in: show the form. Session filters alone are
	// refused by Search, as a corpus listing.
	blank := true
	for k := range q {
		if q.Get(k) != "" {
			blank = false
		}
	}
	if blank {
		render(w, r, d)
		return
	}
	d.Search.Asked = true
	// From the URL, before parsing, so an error page still says the
	// search is within one session, keeps it in the form, and links out.
	d.Search.Session = q.Get("session")
	if d.Search.Session == "" {
		d.Search.Session = q.Get("session_uid")
	}
	// Shown on the page and kept in the form only when it could name a
	// session; a malformed value is refused by the parser below.
	if !recall.ValidSessionUID(d.Search.Session) || strings.ContainsFunc(d.Search.Session, func(r rune) bool { return r >= utf8.RuneSelf }) {
		d.Search.Session = ""
	}
	if d.Search.Session != "" {
		// Lake-wide coverage would contradict a page about one session;
		// a successful search sets the session's own.
		d.Search.Coverage = nil
		all := url.Values{}
		for k, vals := range q {
			if k != "session" && k != "session_uid" && k != "cursor" && k != "limit" && len(vals) > 0 && vals[0] != "" {
				all.Set(k, vals[0])
			}
		}
		d.Search.AllSessions = "/search?" + all.Encode()
		restart := url.Values{}
		for k, vals := range q {
			if k != "cursor" && k != "session" && k != "session_uid" && len(vals) > 0 && vals[0] != "" {
				restart.Set(k, vals[0])
			}
		}
		restart.Set("session", d.Search.Session)
		d.Search.Restart = "/search?" + restart.Encode()
	}
	req, err := parseSearch(q)
	if err == nil {
		ctx, cancel := readContext(r)
		defer cancel()
		var page recall.SearchPage
		req.Scope = scopeOf(r)
		var nav catalog.PageNavigation
		page, nav, err = s.index.SearchNumbered(ctx, req)
		if err == nil {
			for _, h := range page.Items {
				v := splitHit(h)
				if req.Session == "" {
					v.InSession = sessionSearchURL(q, h.SessionUID)
				}
				d.Search.Hits = append(d.Search.Hits, v)
			}

			d.Search.Terms = termViews(page.Terms)
			if scopeOf(r).All() {
				d.Search.Coverage = &page.Coverage
			}
			d.Search.SessionBehind = req.Session != "" && len(page.Items) == 0 && (page.Coverage.Behind > 0 || page.Coverage.Failed > 0)
			d.AsOf = page.AsOf
			// A session search, or a page deeper than the count reached,
			// has no page numbers and pages forward.
			if len(nav.Cursors) == 0 {
				d.Pager = forwardPager(r, page.NextCursor, len(page.Items))
			} else {
				d.Pager = pager(r, nav, nil, page.NextCursor)
			}
			render(w, r, d)
			return
		}
	}
	if errors.Is(err, recall.ErrInvalid) {
		d.Search.Invalid = true
		renderStatus(w, r, d, http.StatusBadRequest)
		return
	}
	if errors.Is(err, recall.ErrQueryTooBroad) {
		d.Search.TooBroad = true
		renderStatus(w, r, d, http.StatusServiceUnavailable)
		return
	}
	if req.Session != "" && errors.Is(err, recall.ErrGenerationChanged) {
		d.Search.Moved = true
		renderStatus(w, r, d, http.StatusConflict)
		return
	}
	if req.Session != "" && errors.Is(err, recall.ErrNotFound) {
		d.Search.Gone = true
		renderStatus(w, r, d, http.StatusNotFound)
		return
	}
	pageError(w, r, err)
}

// excerptPage serves a copy-out span as plain text, for a browser
// without JavaScript and for anyone who would rather select text
// than press a button. text/plain with nosniff is never rendered as
// HTML, whatever the transcript holds.
func (s *Server) excerptPage(w http.ResponseWriter, r *http.Request) {
	req, err := parseExcerpt(r.URL.Query())
	if err == nil {
		ctx, cancel := readContext(r)
		defer cancel()
		req.Origin = s.origin
		var ex recall.Excerpt
		ex, err = s.events.Excerpt(ctx, scopeOf(r), r.PathValue("uid"), req)
		if err == nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(ex.Text))
			return
		}
	}
	status, msg := http.StatusInternalServerError, "The excerpt could not be read."
	var unavailable recall.UnavailableError
	switch {
	case errors.Is(err, recall.ErrInvalid):
		status, msg = http.StatusBadRequest, "That span is not valid: from must be a position in the transcript and count 1 to 200."
	case errors.Is(err, recall.ErrNotFound):
		status, msg = http.StatusNotFound, "This session is not in the lake."
	case errors.Is(err, recall.ErrGenerationChanged):
		status, msg = http.StatusConflict, "This transcript has changed since the span was chosen. Open the current transcript and choose it again."
	case errors.As(err, &unavailable):
		status, msg = http.StatusConflict, "This transcript is not available: "+unavailable.State+"."
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		status, msg = http.StatusServiceUnavailable, "The excerpt took too long to read. Try a shorter span."
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(msg + "\n"))
}

// when shows an RFC 3339 time as UTC to the second, as
// "2026-11-02 22:21:00Z"; the page keeps the full value in the
// element's datetime and title. Anything else is shown as given
// (TKT-01M6F7JMGV9XDW5Z4SZJ74J9H3).
func when(s string) string {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return s
	}
	return t.UTC().Format("2006-01-02 15:04:05Z")
}

// wrapPath is s, escaped, with a line-break opportunity after each /
// and :, so a long path or remote wraps at its separators instead of
// being cut off.
func wrapPath(s string) template.HTML {
	var b strings.Builder
	for _, r := range s {
		b.WriteString(template.HTMLEscapeString(string(r)))
		if r == '/' || r == ':' {
			b.WriteString("<wbr>")
		}
	}
	return template.HTML(b.String())
}

// wideViews are the pages whose tables use the wide main, up to 1600px;
// the rest, prose and short forms, keep the narrow column.
var wideViews = map[string]bool{
	"overview": true, "sessions": true, "detail": true, "search": true, "activity": true,
	"usage": true, "operations": true, "devices": true, "device": true, "review": true,
	"profiles": true, "profile": true, "profile-edit": true, "bays": true, "conflicts": true,
	"registrations": true, "read-tokens": true, "minted": true, "raw": true, "organize": true,
}

// namedItems hands a table template its rows and the device names to
// show machine IDs by.
type namedItems struct {
	Items any
	Names map[string]string
}

// machineNames maps each machine ID to the name of the device bound to
// it. A machine a revoked device was bound to keeps that name unless an
// active device is bound to it now. A device list that cannot be read
// leaves the machines unnamed rather than failing the page.
func (s *Server) machineNames(ctx context.Context) map[string]string {
	names := map[string]string{}
	devices, err := s.catalog.Devices(ctx)
	if err != nil {
		return names
	}
	for _, d := range devices {
		if _, named := names[d.MachineID]; d.MachineID != "" && (!named || d.Revoked.IsZero()) {
			names[d.MachineID] = d.Name
		}
	}
	return names
}
