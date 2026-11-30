package handler

import (
	"context"
	"golang-web/internal/service"
	"golang-web/internal/timeutil"
	"golang-web/internal/validator"
	"golang-web/internal/view"
	"golang-web/web"
	"net/http"
	"time"

	"github.com/sirupsen/logrus"
)

type UsageReportHandler struct {
	Log                *logrus.Logger
	Renderer           *web.Renderer
	UsageReportService *service.UsageReportService
}

func NewUsageReportHandler(log *logrus.Logger, renderer *web.Renderer, s *service.UsageReportService) *UsageReportHandler {
	return &UsageReportHandler{
		Log:                log,
		Renderer:           renderer,
		UsageReportService: s,
	}
}

func (h *UsageReportHandler) Index(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	raw := r.URL.Query().Get("date")

	if raw != "" {
		date, err := timeutil.ParseDateISO(raw)
		if err == nil {
			http.Redirect(w, r, "/reports/usage/"+timeutil.FormatDateISO(date), http.StatusSeeOther)
			return
		}

		h.renderIndex(w, r.Context(), now, "", "", validator.ValidatorErrors{"Date": "Format tanggal tidak valid"})
		return
	}

	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	h.renderIndex(w, r.Context(), now, from, to, nil)
}

func (h *UsageReportHandler) renderIndex(w http.ResponseWriter, ctx context.Context, now time.Time, from, to string, errs validator.ValidatorErrors) {
	rows, err := h.UsageReportService.ListUsageDates(ctx, now)
	if err != nil {
		h.fail(w, err)
		return
	}

	periodSum, ferr, err := h.UsageReportService.GetPeriodSummary(ctx, from, to)
	if err != nil {
		h.fail(w, err)
		return
	}
	if errs == nil {
		errs = ferr
	}

	h.Renderer.Render(w, "reports/usage_index.html", map[string]any{
		"title":         "Laporan Pemakaian",
		"active":        "reports",
		"errors":        errs,
		"date":          timeutil.FormatDateISO(timeutil.Today(now)),
		"dates":         view.UsageDates(rows),
		"periodSummary": view.PeriodUsageSummary(periodSum),
	})
}

func (h *UsageReportHandler) Show(w http.ResponseWriter, r *http.Request) {
	date, err := timeutil.ParseDateISO(r.PathValue("date"))
	if err != nil {
		http.NotFound(w, r)
		return
	}

	report, err := h.UsageReportService.GetUsageReport(r.Context(), date, time.Now())
	if err != nil {
		h.fail(w, err)
		return
	}

	production, rows, summary := view.UsageReport(report)
	compUsages, compProds, menuProds, usageLogs := view.UsageExecutionDetails(report)

	h.Renderer.Render(w, "reports/usage.html", map[string]any{
		"title":                "Laporan Pemakaian",
		"active":               "reports",
		"errors":               nil,
		"production":           production,
		"rows":                 rows,
		"summary":              summary,
		"componentUsages":      compUsages,
		"componentProductions": compProds,
		"menuProductions":      menuProds,
		"usageLogs":            usageLogs,
	})
}

func (h *UsageReportHandler) fail(w http.ResponseWriter, err error) {
	h.Log.WithError(err).Error("usage report request failed")
	http.Error(w, "Terjadi kesalahan pada server", http.StatusInternalServerError)
}
