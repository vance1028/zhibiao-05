// Package api puts the warehouse behind HTTP.
//
// The service has no authentication of its own: the X-Actor header only says who
// is asking, for the books, and X-Tenant says whose rows to read. It is meant for
// local and in-container use.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"

	"zhibiao/internal/errs"
	"zhibiao/internal/model"
	"zhibiao/internal/quality"
	"zhibiao/internal/query"
	"zhibiao/internal/report"
	"zhibiao/internal/scope"
	"zhibiao/internal/shard"
	"zhibiao/internal/store"
	"zhibiao/internal/window"
)

// Deps is what the server needs to answer a request.
type Deps struct {
	Store   *store.Store
	Query   *query.Service
	Shard   *shard.Service
	Quality *quality.Service
	Report  *report.Service
	Logger  *log.Logger
}

// Server answers the requests.
type Server struct {
	deps Deps
	mux  *http.ServeMux
}

// New builds a server.
func New(deps Deps) *Server {
	s := &Server{deps: deps, mux: http.NewServeMux()}
	s.routes()
	return s
}

// ServeHTTP answers one request, turning a panic into a 500.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			if s.deps.Logger != nil {
				s.deps.Logger.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, rec)
			}
			writeJSON(w, http.StatusInternalServerError, map[string]string{
				"code":   string(errs.CodeBadRequest),
				"detail": "the warehouse could not answer that",
			})
		}
	}()
	s.mux.ServeHTTP(w, r)
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /api/sources", s.listSources)
	s.mux.HandleFunc("GET /api/sources/{id}", s.getSource)
	s.mux.HandleFunc("GET /api/metrics", s.listMetrics)
	s.mux.HandleFunc("GET /api/metrics/{id}", s.getMetric)
	s.mux.HandleFunc("GET /api/dims", s.listDims)
	s.mux.HandleFunc("GET /api/dims/{id}", s.getDim)
	s.mux.HandleFunc("GET /api/tenants", s.listTenants)
	s.mux.HandleFunc("GET /api/shards", s.listShards)
	s.mux.HandleFunc("GET /api/buckets", s.buckets)
	s.mux.HandleFunc("GET /api/report/overview", s.overview)
	s.mux.HandleFunc("GET /api/report/sources", s.reportSources)
	s.mux.HandleFunc("GET /api/report/metrics", s.reportMetrics)
	s.mux.HandleFunc("GET /api/report/dims", s.reportDims)
	s.mux.HandleFunc("GET /api/report/tenants", s.reportTenants)
	s.mux.HandleFunc("GET /api/report/health", s.health)
	s.mux.HandleFunc("GET /api/report/quiet", s.quiet)
	s.mux.HandleFunc("GET /api/query/rows", s.rows)
	s.mux.HandleFunc("GET /api/query/metrics/{id}", s.work)
	s.mux.HandleFunc("GET /api/query/metrics/{id}/describe", s.describe)
	s.mux.HandleFunc("GET /api/query/metrics/{id}/series", s.series)
	s.mux.HandleFunc("GET /api/query/metrics/{id}/cut", s.cut)
	s.mux.HandleFunc("GET /api/query/metrics/{id}/fan", s.fan)
	s.mux.HandleFunc("GET /api/query/board", s.board)
}

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// scopeOf builds the terms a query runs under out of the request.
func (s *Server) scopeOf(w http.ResponseWriter, r *http.Request) (context.Context, bool) {
	actor := r.Header.Get("X-Actor")
	if actor == "" {
		writeErr(w, errs.New(errs.CodeNoScope, "this call needs an X-Actor header"))
		return nil, false
	}
	tenantID := r.Header.Get("X-Tenant")
	if tenantID == "" {
		writeErr(w, errs.New(errs.CodeNoScope, "this call needs an X-Tenant header"))
		return nil, false
	}
	tenant, err := s.deps.Store.Tenant(tenantID)
	if err != nil {
		writeErr(w, err)
		return nil, false
	}

	days := 2
	if text := r.URL.Query().Get("days"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 {
			writeErr(w, errs.New(errs.CodeBadRequest, "%q is not a number of days", text))
			return nil, false
		}
		days = n
	}

	now := s.deps.Store.Now()
	to := window.StartOfDay(now).AddDate(0, 0, 1)
	from := window.StartOfDay(now).AddDate(0, 0, -(days - 1))
	held, err := scope.Of(tenant.ID, window.Span{From: from, To: to}, actor, tenant.RawRows)
	if err != nil {
		writeErr(w, err)
		return nil, false
	}
	return scope.With(r.Context(), held), true
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	filter := store.SourceFilter{
		State:   model.SourceState(r.URL.Query().Get("state")),
		ShardID: r.URL.Query().Get("shard_id"),
		Feeding: r.URL.Query().Get("feeding") == "1",
	}
	writeJSON(w, http.StatusOK, sourceViews(s.deps.Store.ListSources(filter), s.deps.Store.Now()))
}

func (s *Server) getSource(w http.ResponseWriter, r *http.Request) {
	source, err := s.deps.Store.Source(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sourceView(source, s.deps.Store.Now()))
}

func (s *Server) listMetrics(w http.ResponseWriter, r *http.Request) {
	filter := store.MetricFilter{
		Kind:     model.Kind(r.URL.Query().Get("kind")),
		SourceID: r.URL.Query().Get("source_id"),
	}
	writeJSON(w, http.StatusOK, metricViews(s.deps.Store.ListMetrics(filter)))
}

func (s *Server) getMetric(w http.ResponseWriter, r *http.Request) {
	metric, err := s.deps.Store.Metric(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, metricView(metric))
}

func (s *Server) listDims(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, dimViews(s.deps.Store.ListDimensions()))
}

func (s *Server) getDim(w http.ResponseWriter, r *http.Request) {
	dim, err := s.deps.Store.Dimension(r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dimView(dim))
}

func (s *Server) listTenants(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Report.Tenants())
}

func (s *Server) listShards(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Store.ListShards())
}

func (s *Server) buckets(w http.ResponseWriter, r *http.Request) {
	grain := window.Grain(r.URL.Query().Get("grain"))
	if grain == "" {
		grain = window.GrainDay
	}
	days := 2
	if text := r.URL.Query().Get("days"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n <= 0 {
			writeErr(w, errs.New(errs.CodeBadRequest, "%q is not a number of days", text))
			return
		}
		days = n
	}

	now := s.deps.Store.Now()
	span := window.Span{
		From: window.StartOfDay(now).AddDate(0, 0, -(days - 1)),
		To:   window.StartOfDay(now).AddDate(0, 0, 1),
	}
	buckets, err := window.Series(span, grain)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"grain":   string(grain),
		"from":    model.Stamp(span.From),
		"to":      model.Stamp(span.To),
		"days":    span.Days(),
		"count":   len(buckets),
		"labels":  window.Labels(buckets),
		"buckets": bucketViews(buckets),
	})
}

func (s *Server) overview(w http.ResponseWriter, _ *http.Request) {
	out, err := s.deps.Report.Overview()
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) reportSources(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Report.Sources())
}

func (s *Server) reportMetrics(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Report.Metrics())
}

func (s *Server) reportDims(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Report.Dimensions())
}

func (s *Server) reportTenants(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.deps.Report.Tenants())
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	out, err := s.deps.Report.Health(s.deps.Store.Now())
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) quiet(w http.ResponseWriter, _ *http.Request) {
	findings := s.deps.Report.Quiet()
	writeJSON(w, http.StatusOK, map[string]any{
		"findings": findings,
		"kinds":    quality.Kinds(findings),
	})
}

func (s *Server) rows(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	events, err := s.deps.Query.Rows(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, eventViews(events))
}

func (s *Server) work(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	figure, err := s.deps.Query.Work(ctx, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, figure)
}

func (s *Server) describe(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	out, err := s.deps.Query.Describe(ctx, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) series(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	grain := window.Grain(r.URL.Query().Get("grain"))
	if grain == "" {
		grain = window.GrainDay
	}
	out, err := s.deps.Query.OverTime(ctx, r.PathValue("id"), grain)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) cut(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	dimID := r.URL.Query().Get("dim_id")
	if dimID == "" {
		writeErr(w, errs.New(errs.CodeBadRequest, "say which dimension to cut by"))
		return
	}
	out, err := s.deps.Query.ByDimension(ctx, r.PathValue("id"), dimID)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) fan(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	scan, err := s.deps.Shard.Run(ctx, r.PathValue("id"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"scan":     scan,
		"named":    scan.Named(),
		"blanks":   scan.Blanks(),
		"balanced": scan.Balanced(),
	})
}

func (s *Server) board(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.scopeOf(w, r)
	if !ok {
		return
	}
	out, err := s.deps.Report.Dashboard(ctx)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(body)
}

func writeErr(w http.ResponseWriter, err error) {
	code := errs.CodeOf(err)
	writeJSON(w, statusOf(code), map[string]string{
		"code":   string(code),
		"detail": errs.DetailOf(err),
	})
}

func statusOf(code errs.Code) int {
	switch code {
	case errs.CodeSourceNotFound, errs.CodeMetricNotFound, errs.CodeTenantNotFound, errs.CodeDimNotFound:
		return http.StatusNotFound
	case errs.CodeNoScope:
		return http.StatusForbidden
	case errs.CodeNoRows, errs.CodeOutOfWindow, errs.CodeNotAggregatable, errs.CodeSourceStale:
		return http.StatusConflict
	default:
		return http.StatusBadRequest
	}
}

// Listen starts the server on an address.
func Listen(addr string, deps Deps) error {
	server := &http.Server{Addr: addr, Handler: New(deps)}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return errs.Wrap(errs.CodeBadRequest, err, "listen on %s", addr)
	}
	return nil
}
