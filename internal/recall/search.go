package recall

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"terva.sh/lampi/internal/catalog"
	"terva.sh/lampi/internal/normalize"
)

// Search limits.
const (
	SearchDefaultLimit = 50
	SearchMaxLimit     = 200
	// QueryMaxBytes caps the query text.
	QueryMaxBytes = 1024
	// QueryMinRunes is the shortest query: the trigram index cannot
	// match fewer characters.
	QueryMinRunes = 3
	// snippetRadius is how many bytes of context a snippet keeps on
	// each side of the match.
	snippetRadius = 120
)

// SearchRequest finds events by literal text, by what kind of event
// they are, or both. Query is matched as a case-insensitive substring
// of content_text, never parsed as FTS or SQL syntax. The event
// filters match exactly. A request needs text or at least one event
// filter; the session filters alone would list the corpus. The session
// filters match the web session list. Since is inclusive and Until
// exclusive, both on recorded time in UTC; an event with no recorded
// time is left out when either is set.
type SearchRequest struct {
	Query    string
	Harness  string
	Project  string
	Unlinked bool
	Since    *time.Time
	Until    *time.Time
	// Event filters. ToolError matches the recorded flag exactly: a
	// result whose harness did not say whether it failed matches
	// neither true nor false.
	EventType string
	Actor     string
	ToolName  string
	ToolError *bool
	RawType   string
	Limit     int
	Cursor    string
	// Session limits hits to one session, by uid, and returns them in
	// transcript order, earliest first, instead of newest indexed first
	// (TKT-01M3S9TWQ40PY6XYSHJZQNJCSC). A session outside Scope is
	// ErrNotFound, as for every other read of one session.
	Session string `json:",omitempty"`
	// Scope drops hits in sessions the caller does not read, before the
	// page limit, so a page is not emptied by newer hits elsewhere. The
	// zero Scope reads nothing. A page can still hold fewer hits than
	// Limit when a hit's generation is stale or its session leaves the
	// scope during the read.
	Scope catalog.Scope
	// ids bounds a numbered browser page to current, readable hits.
	ids []int64
	// scopeUIDs is Scope resolved to session uids as a JSON array, or
	// empty for a scope that reads every bay. The index holds no bays,
	// so narrow fills it from the catalog.
	scopeUIDs string
	// scopeList is the same uids, for coverage.
	scopeList []string
	// deadline is the read deadline that the query's per-row guard
	// enforces, or 0 for none.
	deadline int64
	// afterPos continues a session search after this position, when
	// afterSet, in generation afterGen.
	afterPos int64
	afterGen int64
	afterSet bool
	// unordered drops a session search's transcript order, for a probe
	// that only asks whether a row exists.
	unordered bool
	// retried marks a first session page read again once, after its
	// session moved to a new generation during the first read.
	retried bool
	// deep is a numbered search page past the counted window; its next
	// cursor stays deep.
	deep bool
}

// narrow resolves req.Scope to the sessions it reads, for searchSQL.
func (x *Index) narrow(ctx context.Context, req *SearchRequest) error {
	_, args, uids, err := x.scopeFilter(ctx, req.Scope)
	if err != nil {
		return err
	}
	req.scopeList = uids
	if len(args) == 1 {
		req.scopeUIDs = args[0].(string)
	}
	return nil
}

// EventTypes and Actors are the values the event filters accept: the
// normalized schema's vocabulary, plus unreadable for a line the index
// could not decode.
var (
	EventTypes = []string{normalize.EventMessage, normalize.EventToolCall, normalize.EventToolResult, normalize.EventUsage, normalize.EventCompaction, normalize.EventMeta, normalize.EventError, normalize.EventUnknown, "unreadable"}
	Actors     = []string{normalize.ActorUser, normalize.ActorAssistant, normalize.ActorSystem, normalize.ActorTool, normalize.ActorHarness}
)

// filterMaxBytes caps a free-form exact filter value.
const filterMaxBytes = 256

// Filter is the structured part of req, for a reader that applies it
// to normalized JSONL without the index.
func (req SearchRequest) Filter() EventFilter {
	return EventFilter{Harness: req.Harness, Project: req.Project, Since: req.Since, Until: req.Until,
		EventType: req.EventType, Actor: req.Actor, ToolName: req.ToolName, ToolError: req.ToolError, RawType: req.RawType}
}

func (req SearchRequest) hasEventFilter() bool {
	return req.EventType != "" || req.Actor != "" || req.ToolName != "" || req.ToolError != nil || req.RawType != ""
}

func oneOf(v string, set []string) bool {
	for _, s := range set {
		if v == s {
			return true
		}
	}
	return false
}

// Hit is one matching event. Snippet is plain text around the match;
// MatchStart and MatchLen are byte offsets of the match in it, or
// MatchLen 0 when the match could not be placed.
type Hit struct {
	SessionUID string `json:"session_uid"`
	// NativeID and ProjectLabel are bounded display labels from the
	// catalog, as the session list shows them.
	NativeID     string  `json:"native_session_id"`
	ProjectLabel string  `json:"project_label"`
	Generation   int64   `json:"generation"`
	Position     int64   `json:"position"`
	Link         string  `json:"link"`
	Harness      string  `json:"harness"`
	ProjectID    string  `json:"project_id"`
	EventType    string  `json:"event_type"`
	Actor        string  `json:"actor"`
	ToolName     *string `json:"tool_name"`
	ToolError    *bool   `json:"tool_error"`
	RecordedAt   *string `json:"recorded_at"`
	Snippet      string  `json:"snippet"`
	MatchStart   int     `json:"match_start"`
	MatchLen     int     `json:"match_len"`
}

// SearchPage is one page of hits, newest indexed first. A page can
// hold fewer than the limit when sessions change during the read;
// next_cursor still continues it.
type SearchPage struct {
	Items      []Hit    `json:"items"`
	NextCursor string   `json:"next_cursor"`
	AsOf       string   `json:"as_of"`
	Coverage   Coverage `json:"coverage"`
	// Terms is set only on a first page with no hits from a query of
	// two or more terms: whether each term matches on its own, with the
	// same filters and scope, so a caller can see which one to drop.
	Terms []TermCheck `json:"terms,omitempty"`
}

// TermCheck says whether one query term finds an event on its own.
// Status is one of the TermStatus values.
type TermCheck struct {
	Term     string `json:"term"`
	Phrase   bool   `json:"phrase"`
	Excluded bool   `json:"excluded"`
	Status   string `json:"status"`
}

// TermCheck statuses. A probe answers matches or no_match. An excluded
// term and one too short for the index are not probed. unknown is a
// probe that ran out of its budget or failed, which says nothing about
// the term.
const (
	TermMatches  = "matches"
	TermNoMatch  = "no_match"
	TermExcluded = "excluded"
	TermShort    = "short"
	TermUnknown  = "unknown"
)

// ErrQueryTooBroad is a search that ran out of time on a term matching
// too many events: one too short for the index, checked on every event
// the other terms matched, or, within one session, one so common across
// the lake that walking its matches took the whole budget.
var ErrQueryTooBroad = errors.New("recall: a short term made the search too broad")

// searchCursorVersion is 2 since queries became terms
// (TKT-01M3S9TWEKE9REXY3E7176JE2F). A cursor from before then would
// continue the same query string under different matching, so it is
// refused rather than honoured.
const searchCursorVersion = 2

// searchCursor continues a page: before a doc id, newest indexed first,
// or, for a session search, after a position in transcript order.
type searchCursor struct {
	V      int    `json:"v"`
	Filter string `json:"f"`
	Before int64  `json:"b,omitempty"`
	After  *int64 `json:"a,omitempty"`
	// Gen is the session's indexed generation a session cursor was read
	// in. A position means nothing in another generation.
	Gen int64 `json:"g,omitempty"`
	// Deep marks a page past the numbered window, which the dashboard
	// reads by cursor alone without counting again.
	Deep bool `json:"d,omitempty"`
}

func (req SearchRequest) fingerprint() string {
	req.Cursor = ""
	b, _ := json.Marshal([]any{req, req.Scope.Fingerprint()})
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:12])
}

// ValidateQuery reports whether q is a searchable query, as parseQuery
// reads it. Its error names q.
func ValidateQuery(q string) error {
	_, err := parseQuery(q)
	return err
}

// ftsLiteral quotes q as one FTS5 string: every character inside the
// quotes is literal, and a quote is written twice.
func ftsLiteral(q string) string {
	return `"` + strings.ReplaceAll(q, `"`, `""`) + `"`
}

// Search runs req against the index. Hits whose session is no longer
// ready at that generation are dropped at read time, so a result never
// points at content that is stale, failed or purged.
func (x *Index) Search(ctx context.Context, req SearchRequest) (SearchPage, error) {
	page := SearchPage{Items: []Hit{}, AsOf: time.Now().UTC().Format(time.RFC3339Nano)}
	// Whole-lake coverage goes only to a caller that reads every bay.
	if req.Scope.All() {
		page.Coverage = x.Coverage()
	}
	before, err := req.validate(x.reader)
	if err != nil {
		return page, err
	}
	switch {
	case req.Session != "":
		// A session outside the scope is not found, as it is for every
		// read of one session, rather than an empty page. Inside it, the
		// session filter is the narrowing, and coverage is that session's,
		// so a caller can tell an unindexed session from no matches.
		if err := x.reader.inScope(ctx, req.Scope, req.Session); err != nil {
			return page, err
		}
		// A next page continues by position, which holds only within the
		// generation the cursor was read in: published and indexed. The
		// page query also requires that generation, so a reindex between
		// this check and the query cannot mix two transcripts.
		if req.afterSet {
			if changed, err := x.sessionMoved(ctx, req.Session, req.afterGen); err != nil || changed {
				if err == nil {
					err = ErrGenerationChanged
				}
				return page, err
			}
		}
		cov, err := x.sessionCoverage(ctx, req.Session)
		if err != nil {
			return page, err
		}
		page.Coverage = cov
		// A session not ready, or not yet indexed at its published
		// generation, has no rows a search would show: answer an empty
		// page whose coverage says so, rather than a cursor bound to a
		// generation already replaced, whose next page could only fail.
		// Generation alone decides, as the hit filter does; a head that
		// lags with the same generation still searches.
		if searchable, err := x.sessionSearchable(ctx, req.Session); err != nil || !searchable {
			return page, err
		}
	case req.ids == nil && !req.Scope.All():
		// A numbered page's ids were already narrowed to the scope, and
		// its caller shows coverage only to a caller that reads every bay.
		if err := x.narrow(ctx, &req); err != nil {
			return page, err
		}
		// Any other caller is told coverage of its own sessions, so it
		// can tell an unindexed scope from one without matches.
		cov, err := x.scopeCoverage(ctx, req.scopeList)
		if err != nil {
			return page, err
		}
		page.Coverage = cov
	}
	fp := req.fingerprint()
	terms, _ := parseQuery(req.Query)
	tooBroad := func(err error) error { return searchErr(req, terms, err) }
	req.deadline = scanDeadline(ctx)
	q, args := searchSQLTerms(req, terms, before)
	rows, err := x.db.QueryContext(ctx, q, args...)
	if err != nil {
		return page, tooBroad(err)
	}
	type found struct {
		id  int64
		hit Hit
	}
	var hits []found
	for rows.Next() {
		var f found
		var tool sql.NullString
		var toolErr sql.NullBool
		var rec sql.NullInt64
		var content sql.NullString
		h := &f.hit
		if err := rows.Scan(&f.id, &h.SessionUID, &h.Generation, &h.Position, &h.Harness, &h.ProjectID, &h.EventType, &h.Actor, &tool, &toolErr, &rec, &content); err != nil {
			rows.Close()
			return page, tooBroad(err)
		}
		if tool.Valid {
			h.ToolName = &tool.String
		}
		if toolErr.Valid {
			h.ToolError = &toolErr.Bool
		}
		if rec.Valid {
			s := time.Unix(0, rec.Int64).UTC().Format(time.RFC3339Nano)
			h.RecordedAt = &s
		}
		h.Snippet, h.MatchStart, h.MatchLen = snippetTerms(content.String, terms)
		h.Link = EventLink(h.SessionUID, h.Generation, h.Position)
		hits = append(hits, f)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return page, tooBroad(err)
	}
	more := len(hits) > req.Limit
	if more {
		hits = hits[:req.Limit]
	}
	// An unfilled next page may mean the session moved to a new
	// generation during the read, which the page query left out: say so
	// rather than end early.
	if req.afterSet && !more {
		if changed, err := x.sessionMoved(ctx, req.Session, req.afterGen); err != nil || changed {
			if err == nil {
				err = ErrGenerationChanged
			}
			return page, err
		}
	}
	current := map[string]int64{}
	labels := map[string]catalog.SessionSummary{}
	for _, f := range hits {
		uid := f.hit.SessionUID
		if _, seen := current[uid]; seen {
			continue
		}
		pub, err := x.reader.publication(ctx, uid)
		switch {
		case err == nil && pub.State == "ready":
			current[uid] = pub.Gen
		case err == nil || errors.Is(err, ErrNotFound):
			current[uid] = -1
			continue
		default:
			return page, err
		}
		summary, err := x.reader.catalog.DashboardSession(ctx, req.Scope, uid)
		if errors.Is(err, sql.ErrNoRows) {
			// Not stored, or outside scope: no hit from it is shown.
			current[uid] = -1
			continue
		}
		if err != nil {
			return page, err
		}
		labels[uid] = summary
	}
	for _, f := range hits {
		if current[f.hit.SessionUID] == f.hit.Generation {
			l := labels[f.hit.SessionUID]
			f.hit.NativeID, f.hit.ProjectLabel = l.NativeID, l.ProjectLabel
			page.Items = append(page.Items, f.hit)
		}
	}
	// Within one session, a dropped row means the session moved to a new
	// generation during the read, so a cursor built from these rows
	// could only fail. Answer as for a session not yet searchable.
	if req.Session != "" && len(page.Items) < len(hits) {
		page.Items = []Hit{}
		if page.Coverage, err = x.sessionCoverage(ctx, req.Session); err != nil {
			return page, err
		}
		if req.afterSet {
			// A reader paging the old generation, unless the session is
			// gone or out of scope, which is not found.
			if err := x.reader.inScope(ctx, req.Scope, req.Session); err != nil {
				return page, err
			}
			return page, ErrGenerationChanged
		}
		// A first page whose session is already indexed at its new
		// generation reads it once more; otherwise it reports the
		// session as not searchable yet, and the reader can search again.
		if page.Coverage.Indexed > 0 && !req.retried {
			req.retried = true
			return x.Search(ctx, req)
		}
		if page.Coverage.Behind == 0 && page.Coverage.Failed == 0 {
			page.Coverage.Behind, page.Coverage.Indexed = 1, 0
		}
		return page, nil
	}
	if more {
		last := hits[len(hits)-1]
		c := searchCursor{V: searchCursorVersion, Filter: fp, Before: last.id, Deep: req.deep}
		if req.Session != "" {
			pos := last.hit.Position
			c = searchCursor{V: searchCursorVersion, Filter: fp, After: &pos, Gen: last.hit.Generation}
		}
		page.NextCursor = x.reader.signBody(c)
	}
	// A numbered page reports terms itself, from its own count.
	if len(page.Items) == 0 && !more && before < 0 && !req.afterSet && req.ids == nil && len(terms) > 1 {
		page.Terms = x.probeTerms(ctx, req, terms)
	}
	return page, nil
}

// sessionSearchable reports whether uid is published and indexed at the
// same generation, which is what lets its rows be shown.
func (x *Index) sessionSearchable(ctx context.Context, uid string) (bool, error) {
	pub, err := x.reader.publication(ctx, uid)
	if err != nil || pub.State != "ready" {
		return false, err
	}
	moved, err := x.sessionMoved(ctx, uid, pub.Gen)
	return !moved, err
}

// sessionMoved reports whether uid is no longer published and indexed
// at generation gen.
func (x *Index) sessionMoved(ctx context.Context, uid string, gen int64) (bool, error) {
	pub, err := x.reader.publication(ctx, uid)
	if errors.Is(err, ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if pub.State != "ready" || pub.Gen != gen {
		return true, nil
	}
	var indexed int64
	err = x.db.QueryRowContext(ctx, `SELECT gen FROM indexed WHERE session_uid=?`, uid).Scan(&indexed)
	if errors.Is(err, sql.ErrNoRows) {
		return true, nil
	}
	return err == nil && indexed != gen, err
}

// searchErr is the error a search scan reports: the guard's failure as
// a deadline, and a deadline as ErrQueryTooBroad where a term is the
// likely cause. A session search with text walks the term's whole
// doclist, so a term common across the lake is what runs out of time.
func searchErr(req SearchRequest, terms []queryTerm, err error) error {
	err = scanErr(err)
	if req.Session != "" && ftsMatch(terms) != "" && errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, ErrQueryTooBroad) {
		return fmt.Errorf("%w: %w", ErrQueryTooBroad, err)
	}
	return tooBroadErr(terms, err)
}

// tooBroadErr turns a timeout of a query with a short term into
// ErrQueryTooBroad. A short term is a substring test on every row the
// long terms matched, which can run out of time where the index alone
// would not: say so, and how to narrow it, rather than read_unavailable.
// An excluded short phrase counts too: a NOT LIKE that rejects most rows
// leaves the page unfilled and the scan walking just as long. The
// original error is kept for the log.
func tooBroadErr(terms []queryTerm, err error) error {
	if !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	for _, t := range terms {
		if t.short() {
			return fmt.Errorf("%w: %w", ErrQueryTooBroad, err)
		}
	}
	return err
}

func (req *SearchRequest) validate(reader *Reader) (int64, error) {
	if req.Limit == 0 {
		req.Limit = SearchDefaultLimit
	}
	switch {
	case req.Limit < 1 || req.Limit > SearchMaxLimit:
		return -1, invalid("limit")
	case len(req.Project) > 4096:
		return -1, invalid("project")
	case req.Unlinked && req.Project != "":
		return -1, invalid("unlinked")
	}
	// With neither text nor an event filter, q is what is missing.
	if req.Query != "" || !req.hasEventFilter() {
		if err := ValidateQuery(req.Query); err != nil {
			return -1, err
		}
	}
	if err := req.Filter().Validate(); err != nil {
		return -1, err
	}
	if req.Session != "" && !validUID(req.Session) {
		return -1, invalid("session")
	}
	fp := req.fingerprint()
	var before int64 = -1
	if req.Cursor != "" {
		var c searchCursor
		body, err := reader.verifySigned(req.Cursor)
		if err != nil || json.Unmarshal(body, &c) != nil || c.V != searchCursorVersion || c.Filter != fp {
			return -1, invalid("cursor")
		}
		// The fingerprint binds the session, so the cursor's kind must
		// match the request's.
		switch {
		case req.Session != "" && c.After != nil && *c.After >= 0 && c.Before == 0:
			req.afterPos, req.afterGen, req.afterSet = *c.After, c.Gen, true
		case req.Session == "" && c.After == nil && c.Before > 0:
			// A request already marked deep stays deep; the dashboard sets
			// it before re-reading a page whose count ran out of time.
			before, req.deep = c.Before, req.deep || c.Deep
		default:
			return -1, invalid("cursor")
		}
	}
	return before, nil
}

// searchSQL builds the page query. It is separate so tests can check
// its plan.
func searchSQL(req SearchRequest, before int64) (string, []any) {
	terms, _ := parseQuery(req.Query)
	return searchSQLTerms(req, terms, before)
}

// Zero-hit probes: each reads at most probeRows index rows within
// probeBudget, and all of them together stop at probeTotal, so a report
// never costs the search its answer or much of its time.
const (
	probeRows   = 20
	probeBudget = 300 * time.Millisecond
	probeTotal  = time.Second
)

// probeTerms asks, for each positive long term, whether it finds an
// event on its own under req's filters and scope, run only when the
// whole query found nothing. A row counts only when it would be shown
// as a hit: its session is ready at that generation and inside the
// scope. It is best effort: a probe that fails or runs out of budget is
// unknown, and the search still answers.
func (x *Index) probeTerms(ctx context.Context, req SearchRequest, terms []queryTerm) []TermCheck {
	ctx, cancel := context.WithTimeout(ctx, probeTotal)
	defer cancel()
	out := make([]TermCheck, len(terms))
	req.Limit = probeRows - 1
	live := map[string]int64{}
	for i, t := range terms {
		out[i] = TermCheck{Term: t.Text, Phrase: t.Phrase, Excluded: t.Exclude}
		switch {
		case t.Exclude:
			out[i].Status = TermExcluded
		case t.short():
			out[i].Status = TermShort
		default:
			out[i].Status = TermUnknown
			if found, ok := x.probe(ctx, req, t, live); ok && found {
				out[i].Status = TermMatches
			} else if ok {
				out[i].Status = TermNoMatch
			}
		}
	}
	return out
}

// probe is one term's probe; ok is false when it could not finish.
func (x *Index) probe(ctx context.Context, req SearchRequest, t queryTerm, live map[string]int64) (found, ok bool) {
	if ctx.Err() != nil {
		return false, false
	}
	ctx, cancel := context.WithTimeout(ctx, probeBudget)
	defer cancel()
	req.deadline = scanDeadline(ctx)
	// Existence needs no order: unsorted, a session probe stops at the
	// first matches instead of sorting the term's whole doclist.
	req.unordered = true
	q, args := searchSQLTerms(req, []queryTerm{t}, -1)
	rows, err := x.db.QueryContext(ctx, q, args...)
	if err != nil {
		return false, false
	}
	type row struct {
		uid string
		gen int64
	}
	var seen []row
	for rows.Next() {
		var r row
		var id, pos, rec sql.NullInt64
		var s1, s2, s3, s4, tool, content sql.NullString
		var toolErr sql.NullBool
		if rows.Scan(&id, &r.uid, &r.gen, &pos, &s1, &s2, &s3, &s4, &tool, &toolErr, &rec, &content) != nil {
			rows.Close()
			return false, false
		}
		seen = append(seen, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, false
	}
	for _, r := range seen {
		gen, checked := live[r.uid]
		if !checked {
			gen = -1
			pub, err := x.reader.publication(ctx, r.uid)
			switch {
			case err == nil && pub.State == "ready":
				// As Search does, a session the catalog does not show in
				// this scope yields no hit.
				_, err := x.reader.catalog.DashboardSession(ctx, req.Scope, r.uid)
				switch {
				case err == nil:
					gen = pub.Gen
				case !errors.Is(err, sql.ErrNoRows):
					return false, false
				}
			case err != nil && !errors.Is(err, ErrNotFound):
				return false, false
			}
			live[r.uid] = gen
		}
		if gen == r.gen {
			return true, true
		}
	}
	// None of the first rows is live. More rows may be, past the probe's
	// reach, so say so only when the probe read them all.
	return false, len(seen) < probeRows
}

// searchSQLTerms is searchSQL for the terms parsed from req.Query.
func searchSQLTerms(req SearchRequest, terms []queryTerm, before int64) (string, []any) {
	// With text, FTS5 walks its rowids newest first. Without, the docs
	// primary key does, through an event filter's index.
	// The key must be the table SQLite walks, or it sorts every match.
	from, key := `fts JOIN docs d ON d.id=fts.rowid`, "fts.rowid"
	var where []string
	var args []any
	if req.deadline > 0 {
		// First, so it runs on every row the index yields, before any
		// slower condition. See scanDeadlineFunc.
		where = append(where, scanDeadlineFunc+"(?, d.id)")
		args = append(args, req.deadline)
	}
	if req.ids != nil {
		if len(req.ids) == 0 {
			where = append(where, "0=1")
		} else {
			ids := make([]string, len(req.ids))
			for i, id := range req.ids {
				ids[i] = strconv.FormatInt(id, 10)
			}
			where = append(where, "d.id IN ("+strings.Join(ids, ",")+")")
		}
	}
	if req.scopeUIDs != "" {
		// The unary plus keeps the scope a filter: as an index choice it
		// would sort every event in the scope instead of walking newest
		// first and stopping at the limit.
		where = append(where, "+d.session_uid IN (SELECT value FROM json_each(?))")
		args = append(args, req.scopeUIDs)
	}
	order := key + " DESC"
	match := ftsMatch(terms)
	if req.Session != "" {
		// Transcript order. With text, FTS5 still drives: the session is
		// a filter (the unary plus keeps it from being an index choice),
		// and only that session's matches are sorted. Driving from
		// docs_session and testing the match per row costs a walk of the
		// term's whole doclist on every row, which on a lake of 2.8M
		// events took a minute or more for a rare term
		// (TKT-01M3S9TWGZBF1SCKTKTE976ABH). Without text, docs_session
		// already holds the session in position order.
		if !req.unordered {
			order = "d.pos ASC"
		}
		if match != "" {
			where = append(where, "+d.session_uid=?")
		} else {
			where = append(where, "d.session_uid=?")
		}
		args = append(args, req.Session)
		if req.afterSet {
			where = append(where, "d.pos>?", "i.gen=?")
			args = append(args, req.afterPos, req.afterGen)
		}
	}
	if match != "" {
		where = append(where, "fts MATCH ?")
		args = append(args, match)
		// A term the trigram index cannot match is a substring test on
		// the rows it did. LIKE folds ASCII case only, which is what a
		// one- or two-character term usually is.
		for _, t := range terms {
			if !t.short() {
				continue
			}
			op := "LIKE"
			if t.Exclude {
				op = "NOT LIKE"
			}
			where = append(where, "d.content "+op+" ? ESCAPE '\\'")
			args = append(args, likePattern(t.Text))
		}
	} else if req.Session != "" {
		from, order = `docs d INDEXED BY docs_session`, "d.pos ASC"
	} else {
		from, key = `docs d`, "d.id"
		order = key + " DESC"
	}
	if before > 0 {
		where = append(where, key+"<?")
		args = append(args, before)
	}
	for _, f := range []struct {
		col, val string
	}{{"d.event_type", req.EventType}, {"d.actor", req.Actor}, {"d.tool_name", req.ToolName}, {"d.raw_type", req.RawType}} {
		if f.val != "" {
			where = append(where, f.col+"=?")
			args = append(args, f.val)
		}
	}
	if req.ToolError != nil {
		where = append(where, "d.tool_error=?")
		args = append(args, *req.ToolError)
	}
	if req.Harness != "" {
		where = append(where, "d.harness=?")
		args = append(args, req.Harness)
	}
	if req.Project != "" {
		where = append(where, "d.project_id=?")
		args = append(args, req.Project)
	} else if req.Unlinked {
		where = append(where, "d.project_id=''")
	}
	if req.Since != nil {
		where = append(where, "d.recorded_ns>=?")
		args = append(args, req.Since.UnixNano())
	}
	if req.Until != nil {
		where = append(where, "d.recorded_ns<?")
		args = append(args, req.Until.UnixNano())
	}
	args = append(args, req.Limit+1)
	q := `SELECT d.id,d.session_uid,i.gen,d.pos,d.harness,d.project_id,d.event_type,d.actor,d.tool_name,d.tool_error,d.recorded_ns,d.content
		FROM ` + from + ` JOIN indexed i ON i.session_uid=d.session_uid
		WHERE ` + strings.Join(append(where, "1=1"), " AND ") + ` ORDER BY ` + order + ` LIMIT ?`
	return q, args
}

func validHarness(h string) bool {
	switch h {
	case "", "terva", "claude", "codex", "opencode", "cursor", "cursor-cli", "grok":
		return true
	}
	return false
}

// snippetTerms is snippet around the first positive term that content
// holds, trying the long terms before the short ones, since a short
// term often occurs by chance. With none placed, it is the start of
// content with no match marked.
func snippetTerms(content string, terms []queryTerm) (string, int, int) {
	for _, long := range []bool{true, false} {
		for _, t := range terms {
			if t.Exclude || t.short() == long {
				continue
			}
			if start, _ := foldIndex(content, t.Text); start >= 0 {
				return snippet(content, t.Text)
			}
		}
	}
	return snippet(content, "")
}

// snippet cuts plain text around the first case-insensitive occurrence
// of q in content. Line breaks and tabs become spaces, one byte for one
// byte, so the offsets hold. When q cannot be placed, the snippet is the
// start of content with no match marked.
func snippet(content, q string) (string, int, int) {
	start, end := foldIndex(content, q)
	if start < 0 {
		return flatten(truncate(content, 2*snippetRadius)), 0, 0
	}
	from := max(0, start-snippetRadius)
	for from > 0 && !utf8.RuneStart(content[from]) {
		from--
	}
	to := min(len(content), end+snippetRadius)
	for to < len(content) && !utf8.RuneStart(content[to]) {
		to++
	}
	prefix, suffix := "", ""
	if from > 0 {
		prefix = "…"
	}
	if to < len(content) {
		suffix = "…"
	}
	return prefix + flatten(content[from:to]) + suffix, len(prefix) + start - from, end - start
}

func flatten(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == '\t' {
			return ' '
		}
		return r
	}, s)
}

// foldIndex finds q in s under simple case folding and returns the
// byte range in s, or -1.
func foldIndex(s, q string) (int, int) {
	qr := []rune(q)
	if len(qr) == 0 {
		return -1, -1
	}
	for i := 0; i < len(s); {
		j, k := i, 0
		for k < len(qr) && j < len(s) {
			r, n := utf8.DecodeRuneInString(s[j:])
			if !equalFold(r, qr[k]) {
				break
			}
			j += n
			k++
		}
		if k == len(qr) {
			return i, j
		}
		_, n := utf8.DecodeRuneInString(s[i:])
		i += n
	}
	return -1, -1
}

func equalFold(a, b rune) bool {
	if a == b {
		return true
	}
	return unicode.ToLower(a) == unicode.ToLower(b)
}
