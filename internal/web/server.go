// Package web serves the read-only browser surface. It owns no device tokens.
package web

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"terva.sh/lampi/internal/catalog"
	"terva.sh/lampi/internal/config"
	"terva.sh/lampi/internal/recall"
	"terva.sh/lampi/internal/reqlog"
	"terva.sh/lampi/internal/webauth"
	"terva.sh/lampi/internal/webconfig"
)

type Server struct {
	catalog *catalog.Catalog
	events  *recall.Reader
	// index is the search index. Nil turns search off.
	index *recall.Index
	auth  *webauth.Browser
	// origin is the configured base URL, used to make copied links
	// absolute.
	origin string
	// reg serves registration codes to operators. Nil leaves the routes
	// out.
	reg *Registrations
	// ops is what the operations page reads from the process. Nil
	// shows those figures as unknown.
	ops   *Operations
	mints mintLimit
	// attempts recognises a mint form sent twice.
	attempts mintAttempts
	// pickers caches the sessions filters' choices by scope.
	pickers pickerCache
	// clock replaces time.Now in tests.
	clock func() time.Time
	log   *slog.Logger
}

// New builds a handler mounted inside api.Server's request accounting.
// Transcript text is read only through reader, and search only through
// index, which may be nil. client is nil in production; tests supply
// the trust pool of their synthetic HTTPS IdP. reg, when not nil, lets
// operators manage registration codes. ops, when not nil, supplies the
// process figures on the operations page.
func New(cfg webconfig.Config, cat *catalog.Catalog, reader *recall.Reader, index *recall.Index, reg *Registrations, ops *Operations, client *http.Client, loggers ...*slog.Logger) (http.Handler, error) {
	auth, err := webauth.New(cfg, client)
	if err != nil {
		return nil, err
	}
	if len(loggers) > 0 {
		auth.Logger = loggers[0]
	}
	s := &Server{catalog: cat, events: reader, index: index, auth: auth, origin: cfg.BaseURL, reg: reg, ops: ops, log: auth.Logger}
	if cat != nil {
		if err := SeedBayGrants(s.log, cat, cfg); err != nil {
			return nil, err
		}
	}
	m := http.NewServeMux()
	auth.Routes(m)
	get := func(path string, h http.HandlerFunc) { m.Handle("GET "+path, s.guardRead(h)) }
	get("/api/web/v1/overview", s.overview)
	get("/api/web/v1/sessions", s.sessions)
	get("/api/web/v1/sessions/{uid}", s.session)
	get("/api/web/v1/sessions/{uid}/{collection}", s.records)
	get("/api/web/v1/sessions/{uid}/events", s.sessionEvents)
	get("/api/web/v1/sessions/{uid}/excerpt", s.sessionExcerpt)
	get("/api/web/v1/sessions/{uid}/diagnosis", s.sessionDiagnosis)
	get("/api/web/v1/conflicts", s.conflicts)
	get("/api/web/v1/conflicts/{id}", s.conflictAPI)
	get("/api/web/v1/search", s.search)
	get("/api/web/v1/activity", s.activity)
	get("/api/web/v1/tools", s.tools)
	get("/api/web/v1/diagnosis", s.lakeDiagnosis)
	get("/api/web/v1/operations", s.operations)
	get("/api/web/v1/devices", s.devices)
	get("/api/web/v1/devices/{id}", s.device)
	get("/api/web/v1/profiles", s.profiles)
	get("/api/web/v1/profiles/{name}", s.profile)
	get("/api/web/v1/review", s.review)
	s.pageRoutes(m)
	s.maintenanceRoutes(m)
	s.registrationRoutes(m)
	s.readEventRoutes(m)
	s.readToolRoutes(m)
	s.readDiagnosisRoutes(m)
	s.readDiscoveryRoutes(m)
	s.migrationPreviewRoutes(m)
	s.mcpRoutes(m)
	return webauth.Headers(withServer(s, m)), nil
}

// serverKey carries the Server in a request's context, so the page
// layout can read what every page's header shows.
type serverKey struct{}

func withServer(s *Server, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), serverKey{}, s)))
	})
}

// readTimeout bounds one read of the catalog, an event page or search.
const readTimeout = 5 * time.Second

func readContext(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), readTimeout)
}
func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// fail writes err's status and code. A 500 keeps err for the lake's
// access log line; the body names only the code, because the detail
// can name a lake path.
func fail(w http.ResponseWriter, r *http.Request, err error) {
	status, body := failure(err)
	if status >= 500 {
		reqlog.Note(r, err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// failure is the status and body fail answers err with. The body's
// error is the code; MCP tool errors carry the same body.
func failure(err error) (int, map[string]string) {
	status, code := 500, "read_failed"
	body := map[string]string{}
	var unavailable recall.UnavailableError
	var filter *recall.FilterError
	if errors.As(err, &filter) {
		// The parameter name only, never its value.
		body["param"] = filter.Param
	}
	switch {
	case errors.As(err, &unavailable):
		status, code = 409, "transcript_unavailable"
		body["state"] = unavailable.State
	case errors.Is(err, errSearchOff):
		status, code = 503, "search_unavailable"
	case errors.Is(err, recall.ErrGenerationChanged):
		status, code = 409, "generation_changed"
	case errors.Is(err, catalog.ErrSelectionLimit), errors.Is(err, catalog.ErrMigrationSize):
		status, code = 400, "selection_too_large"
	case errors.Is(err, catalog.ErrSelection), errors.Is(err, catalog.ErrMigrationInput), errors.Is(err, catalog.ErrSameBay), errors.Is(err, catalog.ErrBayName), errors.Is(err, catalog.ErrRuleEmpty):
		status, code = 400, "invalid_request"
	case errors.Is(err, catalog.ErrBaySelection):
		status, code = 400, "invalid_bay_selection"
	case errors.Is(err, recall.ErrInvalid):
		status, code = 400, "invalid_request"
	case errors.Is(err, recall.ErrTooManyValues):
		status, code = 400, "too_many_values"
	case errors.Is(err, recall.ErrNotFound):
		status, code = 404, "not_found"
	case errors.Is(err, catalog.ErrPage):
		status, code = 400, "invalid_filters_or_cursor"
	case errors.Is(err, sql.ErrNoRows):
		status, code = 404, "not_found"
	case errors.Is(err, recall.ErrQueryTooBroad):
		// Before read_unavailable: the fix is in the query, not a retry.
		status, code = 503, "query_too_broad"
	case errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled):
		status, code = 503, "read_unavailable"
	case errors.Is(err, errToolRate):
		status, code = 429, "rate_limited"
	}
	body["error"] = code
	return status, body
}

// parsePage reads a list request. collection is the records collection
// asked for, or empty for sessions: current is for artifacts and
// resolved for conflicts.
func parsePage(q url.Values, sessionFilters bool, collection string) (catalog.PageRequest, error) {
	var p catalog.PageRequest
	for k, v := range q {
		if len(v) != 1 {
			return p, catalog.ErrPage
		}
		switch k {
		case "limit", "cursor":
		case "harness", "project", "unlinked", "state", "remote", "folder", "machine", "match":
			if !sessionFilters {
				return p, catalog.ErrPage
			}
		case "current":
			if collection != "artifacts" {
				return p, catalog.ErrPage
			}
		case "resolved":
			if collection != "conflicts" {
				return p, catalog.ErrPage
			}
		default:
			return p, catalog.ErrPage
		}
	}
	p.Harness = q.Get("harness")
	p.Project = q.Get("project")
	p.Machine = q.Get("machine")
	// remote and folder name a prefix each; match is the dashboard's one
	// Project box, a folder when it starts with / and a remote otherwise
	// (TKT-01M6F7JMQYGY3WGGV55H0M3FR5). A remote is compared as allow
	// rules compare it, so git@host:owner and https://host/owner agree.
	remote, folder := q.Get("remote"), q.Get("folder")
	// A typed match replaces both, so a form that carries remote and
	// folder in hidden fields can be narrowed again from its box.
	if m := strings.TrimSpace(q.Get("match")); m != "" {
		remote, folder = "", ""
		if strings.HasPrefix(m, "/") {
			folder = m
		} else {
			remote = m
		}
	}
	if remote != "" {
		p.Remote = config.NormalizeRemote(remote)
		if p.Remote == "" {
			return p, catalog.ErrPage
		}
	}
	if folder != "" {
		p.Folder = path.Clean(folder)
	}
	p.State = q.Get("state")
	p.Cursor = q.Get("cursor")
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > 200 {
			return p, catalog.ErrPage
		}
		p.Limit = n
	}
	for _, entry := range []struct {
		key  string
		dest *bool
	}{{"unlinked", &p.Unlinked}, {"current", &p.Current}, {"resolved", &p.Resolved}} {
		if !q.Has(entry.key) {
			continue
		}
		raw := q.Get(entry.key)
		if raw == "true" {
			*entry.dest = true
		} else if raw != "false" {
			return p, catalog.ErrPage
		}
	}
	return p, nil
}
func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) != 0 {
		fail(w, r, catalog.ErrPage)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardOverview(ctx, scopeOf(r))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}
func (s *Server) sessions(w http.ResponseWriter, r *http.Request) {
	p, err := parsePage(r.URL.Query(), true, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardSessions(ctx, scopeOf(r), p)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}
func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	if len(r.URL.Query()) != 0 {
		fail(w, r, catalog.ErrPage)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardSession(ctx, scopeOf(r), r.PathValue("uid"))
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}
func (s *Server) records(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("collection")
	p, err := parsePage(r.URL.Query(), false, kind)
	if err != nil {
		fail(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	uid := r.PathValue("uid")
	if _, err := s.catalog.DashboardSession(ctx, scopeOf(r), uid); err != nil {
		fail(w, r, err)
		return
	}
	v, err := s.catalog.DashboardRecords(ctx, scopeOf(r), uid, kind, p)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}
func (s *Server) conflicts(w http.ResponseWriter, r *http.Request) {
	p, err := parsePage(r.URL.Query(), false, "conflicts")
	if err != nil {
		fail(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.DashboardRecords(ctx, scopeOf(r), "", "conflicts", p)
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}

// parseActivity reads bucket, from, until and harness. Each appears at
// most once and nothing else is accepted. An empty value takes the
// default, so a plain HTML form can submit every field.
func parseActivity(q url.Values) (catalog.ActivityRequest, error) {
	var req catalog.ActivityRequest
	for k, v := range q {
		if len(v) != 1 {
			return req, catalog.ErrPage
		}
		switch k {
		case "bucket", "from", "until", "harness":
		default:
			return req, catalog.ErrPage
		}
	}
	req.Bucket = q.Get("bucket")
	req.Harness = q.Get("harness")
	for _, f := range []struct {
		key  string
		dest *time.Time
	}{{"from", &req.From}, {"until", &req.Until}} {
		raw := q.Get(f.key)
		if raw == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, raw)
		// The catalog reads a zero time as "not given", and year 1 parses
		// to exactly that, so anything before 1970 is refused here.
		if err != nil || t.Before(time.Unix(0, 0)) {
			return req, catalog.ErrPage
		}
		*f.dest = t
	}
	return req, nil
}
func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	req, err := parseActivity(r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.catalog.Activity(ctx, scopeOf(r), req, time.Now())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) guardRead(next http.HandlerFunc) http.Handler {
	return s.auth.Guard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(r.URL.RawQuery) > 16384 {
			fail(w, r, catalog.ErrPage)
			return
		}
		id, _ := webauth.Current(r)
		scope, err := s.catalog.ScopeFor(r.Context(), id.Admin, id.Groups)
		if err != nil {
			fail(w, r, err)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), scopeKey{}, scope)))
	}))
}

type scopeKey struct{}

// scopeOf is the bays the signed-in user reads, set by guardRead: every
// bay for an admin, and otherwise the bays its IdP groups hold read on
// (TKT-01M3N8KHW5). A request that did not pass guardRead gets the zero
// Scope, which reads nothing.
func scopeOf(r *http.Request) catalog.Scope { return scopeIn(r.Context()) }

// scopeIn is scopeOf for a context derived from the request's.
func scopeIn(ctx context.Context) catalog.Scope {
	scope, _ := ctx.Value(scopeKey{}).(catalog.Scope)
	return scope
}

// parseEvents reads from, limit, cursor and gen, and max_bytes when a
// caller lists it in extra. Every key appears at most once and nothing
// else is accepted.
func parseEvents(q url.Values, extra ...string) (recall.EventRequest, error) {
	var req recall.EventRequest
	if err := checkParams(q, append([]string{"from", "limit", "cursor", "gen"}, extra...)...); err != nil {
		return req, err
	}
	for _, f := range []struct {
		key  string
		dest *int64
	}{{"from", &req.From}, {"gen", &req.Gen}} {
		if !q.Has(f.key) {
			continue
		}
		n, err := strconv.ParseInt(q.Get(f.key), 10, 64)
		if err != nil || n < 0 {
			return req, &recall.FilterError{Param: f.key}
		}
		*f.dest = n
	}
	req.Pinned = q.Has("gen")
	if q.Has("limit") {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > recall.MaxLimit {
			return req, &recall.FilterError{Param: "limit"}
		}
		req.Limit = n
	}
	if q.Has("max_bytes") {
		n, err := strconv.Atoi(q.Get("max_bytes"))
		if err != nil || n < recall.EventMinBytes || n > recall.PageBytes {
			return req, &recall.FilterError{Param: "max_bytes"}
		}
		req.MaxBytes = n
	}
	req.Cursor = q.Get("cursor")
	if q.Has("cursor") && req.Cursor == "" {
		return req, &recall.FilterError{Param: "cursor"}
	}
	return req, nil
}

// checkParams refuses a parameter that is not in allowed, without
// naming it, since an unknown name could be anything, and then names
// the first, in sorted order, that is given more than once, so the same
// request always gets the same answer.
func checkParams(q url.Values, allowed ...string) error {
	keys := slices.Sorted(maps.Keys(q))
	for _, k := range keys {
		if !slices.Contains(allowed, k) {
			return recall.ErrInvalid
		}
	}
	for _, k := range keys {
		if len(q[k]) != 1 {
			return &recall.FilterError{Param: k}
		}
	}
	return nil
}

func (s *Server) sessionEvents(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.eventPage(ctx, scopeOf(r), r.PathValue("uid"), r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}

// eventPage is one events page for scope, as the browser route and
// the MCP read_events tool ask for it with the same parameters.
func (s *Server) eventPage(ctx context.Context, scope catalog.Scope, uid string, q url.Values) (recall.EventPage, error) {
	selected, query, selectErr := s.selectedReadScope(ctx, scope, q)
	if selectErr != nil {
		return recall.EventPage{}, selectErr
	}
	scope, q = selected, query
	req, err := parseEvents(q, "max_bytes")
	if err != nil {
		return recall.EventPage{}, err
	}
	return s.events.Events(ctx, scope, uid, req)
}

// errSearchOff is a search request to a lake with no index.
var errSearchOff = errors.New("web: search is not enabled")

// parseSearch reads a search request. Empty filter values mean no
// filter, so the plain HTML form can submit every field. Dates are
// RFC 3339 or YYYY-MM-DD in UTC; a date-only until covers that whole
// day.
func parseSearch(q url.Values) (recall.SearchRequest, error) {
	var req recall.SearchRequest
	if err := checkParams(q, "q", "harness", "project", "unlinked", "since", "until", "limit", "cursor", "event_type", "actor", "tool", "tool_error", "raw_type", "session", "session_uid"); err != nil {
		return req, err
	}
	req.Query = q.Get("q")
	req.Harness = q.Get("harness")
	req.Project = q.Get("project")
	req.Cursor = q.Get("cursor")
	req.EventType = q.Get("event_type")
	req.Actor = q.Get("actor")
	req.ToolName = q.Get("tool")
	req.RawType = q.Get("raw_type")
	// session_uid is the name every other tool uses for a session, and
	// the name a hit carries, so it is accepted too, but not both.
	name := "session"
	req.Session = q.Get("session")
	if q.Has("session_uid") {
		if q.Has("session") {
			return req, &recall.FilterError{Param: "session_uid"}
		}
		name, req.Session = "session_uid", q.Get("session_uid")
	}
	// Present but empty is refused, not read as no session: a search
	// meant for one session must not quietly widen to every session.
	if (q.Has(name) && req.Session == "") || (req.Session != "" && (!recall.ValidSessionUID(req.Session) || strings.ContainsFunc(req.Session, func(r rune) bool { return r >= utf8.RuneSelf }))) {
		return req, &recall.FilterError{Param: name}
	}
	switch q.Get("tool_error") {
	case "":
	case "true", "false":
		v := q.Get("tool_error") == "true"
		req.ToolError = &v
	default:
		return req, &recall.FilterError{Param: "tool_error"}
	}
	if q.Has("unlinked") {
		switch q.Get("unlinked") {
		case "true":
			req.Unlinked = true
		case "false", "":
		default:
			return req, &recall.FilterError{Param: "unlinked"}
		}
	}
	if q.Has("limit") && q.Get("limit") != "" {
		n, err := strconv.Atoi(q.Get("limit"))
		if err != nil || n < 1 || n > recall.SearchMaxLimit {
			return req, &recall.FilterError{Param: "limit"}
		}
		req.Limit = n
	}
	for _, f := range []struct {
		key  string
		dest **time.Time
		end  bool
	}{{"since", &req.Since, false}, {"until", &req.Until, true}} {
		raw := q.Get(f.key)
		if raw == "" {
			continue
		}
		t, err := recall.ParseWhen(raw, f.end)
		if err != nil {
			return req, &recall.FilterError{Param: f.key}
		}
		*f.dest = &t
	}
	return req, nil
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.runSearch(ctx, scopeOf(r), r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}

// runSearch is one search page for scope, as the browser route and the
// MCP search tool ask for it with the same parameters.
func (s *Server) runSearch(ctx context.Context, scope catalog.Scope, q url.Values) (recall.SearchPage, error) {
	selected, query, selectErr := s.selectedReadScope(ctx, scope, q)
	if selectErr != nil {
		return recall.SearchPage{}, selectErr
	}
	scope, q = selected, query
	if s.index == nil {
		return recall.SearchPage{}, errSearchOff
	}
	req, err := parseSearch(q)
	if err != nil {
		return recall.SearchPage{}, err
	}
	req.Scope = scope
	return s.index.Search(ctx, req)
}

// parseExcerpt reads from, count and gen for a copy-out span.
func parseExcerpt(q url.Values) (recall.ExcerptRequest, error) {
	var req recall.ExcerptRequest
	if err := checkParams(q, "from", "count", "gen"); err != nil {
		return req, err
	}
	for _, f := range []struct {
		key string
		dst *int64
	}{{"from", &req.From}, {"gen", &req.Gen}} {
		if !q.Has(f.key) {
			continue
		}
		n, err := strconv.ParseInt(q.Get(f.key), 10, 64)
		if err != nil || n < 0 {
			return req, &recall.FilterError{Param: f.key}
		}
		*f.dst = n
	}
	req.Pinned = q.Has("gen")
	if q.Has("count") {
		n, err := strconv.Atoi(q.Get("count"))
		if err != nil || n < 1 || n > recall.ExcerptMaxEvents {
			return req, &recall.FilterError{Param: "count"}
		}
		req.Count = n
	} else {
		req.Count = recall.ExcerptMaxEvents
	}
	return req, nil
}

func (s *Server) sessionExcerpt(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := readContext(r)
	defer cancel()
	v, err := s.excerpt(ctx, scopeOf(r), r.PathValue("uid"), r.URL.Query())
	if err != nil {
		fail(w, r, err)
		return
	}
	writeJSON(w, v)
}

// excerpt is a copy-out span for scope, as the browser route and the
// MCP copy_excerpt tool ask for it with the same parameters.
func (s *Server) excerpt(ctx context.Context, scope catalog.Scope, uid string, q url.Values) (recall.Excerpt, error) {
	selected, query, selectErr := s.selectedReadScope(ctx, scope, q)
	if selectErr != nil {
		return recall.Excerpt{}, selectErr
	}
	scope, q = selected, query
	req, err := parseExcerpt(q)
	if err != nil {
		return recall.Excerpt{}, err
	}
	req.Origin = s.origin
	return s.events.Excerpt(ctx, scope, uid, req)
}

// SeedBayGrants gives the groups the web config maps to viewer or
// operator the default bay, once per lake, so upgrading to bays changes
// nothing a signed-in user reads (TKT-01M3N8KHW5). No group is made
// admin. It logs what it granted, and warns about any viewer or
// operator group that holds no bay, since such a group signs in to an
// empty dashboard. The audit lines stay queued for the next flush.
func SeedBayGrants(log *slog.Logger, cat *catalog.Catalog, cfg webconfig.Config) error {
	ctx := context.Background()
	viewers, operators := cfg.GroupsWithRole(webconfig.RoleViewer), cfg.GroupsWithRole(webconfig.RoleOperator)
	made, _, err := cat.SeedRoleGrants(ctx, viewers, operators, time.Now())
	if err != nil {
		return err
	}
	if log == nil {
		return nil
	}
	for _, g := range made {
		log.Info("bays: granted a web group the default bay on upgrade", "group", g.Principal, "permission", g.Permission)
	}
	for _, g := range append(viewers, operators...) {
		bays, err := cat.GroupBays(ctx, []string{g}, catalog.PermRead)
		if err != nil {
			return err
		}
		if len(bays) == 0 {
			log.Warn("bays: a web group holds no bay and reads no sessions; grant it one with terva-lampi serve bays grant", "group", g, "role", cfg.OIDC.RoleMap[g])
		}
	}
	return nil
}
