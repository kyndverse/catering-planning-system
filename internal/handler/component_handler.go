package handler

import (
	"context"
	"errors"
	"fmt"
	"golang-web/internal/model"
	"golang-web/internal/service"
	"golang-web/internal/timeutil"
	"golang-web/internal/validator"
	"golang-web/internal/view"
	"golang-web/web"
	"net/http"
	"strconv"
	"time"

	"github.com/sirupsen/logrus"
)

type ComponentHandler struct {
	Log              *logrus.Logger
	Renderer         *web.Renderer
	ComponentService *service.ComponentService
	StockService     *service.StockService
}

func NewComponentHandler(log *logrus.Logger, renderer *web.Renderer, compSvc *service.ComponentService, stockSvc *service.StockService) *ComponentHandler {
	return &ComponentHandler{
		Log:              log,
		Renderer:         renderer,
		ComponentService: compSvc,
		StockService:     stockSvc,
	}
}

func (h *ComponentHandler) Index(w http.ResponseWriter, r *http.Request) {
	stocks, productions, err := h.ComponentService.ListComponentOverview(r.Context())
	if err != nil {
		h.fail(w, err, "gagal memuat data produksi komponen")
		return
	}

	h.Renderer.Render(w, "components/index.html", map[string]any{
		"title":       "Produksi Komponen",
		"active":      "components",
		"stocks":      view.ComponentStockRows(stocks),
		"productions": view.ComponentProductionRows(productions),
	})
}

func (h *ComponentHandler) NewPage(w http.ResponseWriter, r *http.Request) {
	today := timeutil.FormatDateISO(timeutil.Today(time.Now()))
	req := model.CreateComponentProductionRequest{
		RecipeID:       r.URL.Query().Get("recipe_id"),
		ProductionDate: today,
		TargetQty:      r.URL.Query().Get("target_qty"),
		ActualQty:      r.URL.Query().Get("target_qty"),
	}
	if r.URL.Query().Get("production_date") != "" {
		req.ProductionDate = r.URL.Query().Get("production_date")
	}

	h.renderNewForm(w, r.Context(), req, nil)
}

func (h *ComponentHandler) Create(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	req := model.CreateComponentProductionRequest{
		RecipeID:       r.PostForm.Get("recipe_id"),
		ProductionDate: r.PostForm.Get("production_date"),
		TargetQty:      r.PostForm.Get("target_qty"),
		ActualQty:      r.PostForm.Get("actual_qty"),
		Note:           r.PostForm.Get("note"),
		Item:           r.PostForm["item"],
		Quantity:       r.PostForm["quantity"],
	}

	id, fe, err := h.ComponentService.RecordComponentProduction(r.Context(), req, time.Now())
	if err != nil {
		h.fail(w, err, "gagal menyimpan produksi komponen")
		return
	}
	if fe != nil {
		h.renderNewForm(w, r.Context(), req, fe)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/components/%d", id), http.StatusSeeOther)
}

func (h *ComponentHandler) Show(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	detail, err := h.ComponentService.GetComponentProductionDetail(r.Context(), id)
	if errors.Is(err, service.ErrComponentProductionNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.fail(w, err, "gagal memuat detail produksi komponen")
		return
	}

	rows := view.ComponentProductionRows([]model.ComponentProductionSummary{detail.Summary})
	usages := view.MaterialUsageViews(detail.Usages, detail.Summary.TotalCost)

	h.Renderer.Render(w, "components/show.html", map[string]any{
		"title":      "Detail Produksi Komponen",
		"active":     "components",
		"production": rows[0],
		"usages":     usages,
	})
}

func (h *ComponentHandler) renderNewForm(w http.ResponseWriter, ctx context.Context, req model.CreateComponentProductionRequest, fe validator.ValidatorErrors) {
	compOpts, err := h.ComponentService.ListComponentOptions(ctx)
	if err != nil {
		h.fail(w, err, "gagal memuat pilihan komponen")
		return
	}
	ingOpts, err := h.StockService.ListIngredientOptions(ctx)
	if err != nil {
		h.fail(w, err, "gagal memuat pilihan bahan baku")
		return
	}

	var selectedRecipe *model.ComponentRecipeOption
	var plannedItems []model.ProductionPlannedItem
	var extraLines []ExtraUsageLine

	if recipeID, err := strconv.ParseInt(req.RecipeID, 10, 64); err == nil && recipeID > 0 {
		rec, planned, resolvedTarget, err := h.ComponentService.PreviewComponentProduction(ctx, recipeID, req.TargetQty)
		if err != nil {
			h.fail(w, err, "gagal menghitung kebutuhan komponen")
			return
		}
		if rec != nil {
			selectedRecipe = rec
			if req.TargetQty == "" {
				req.TargetQty = view.FormatQuantity(resolvedTarget)
			}
			if req.ActualQty == "" {
				req.ActualQty = view.FormatQuantity(resolvedTarget)
			}
			plannedItems, extraLines = mergePlannedAndExtraLines(planned, req.Item, req.Quantity)
		}
	} else {
		_, extraLines = mergePlannedAndExtraLines(nil, req.Item, req.Quantity)
	}
	extraLines = padExtraLines(extraLines, 2)

	h.Renderer.Render(w, "components/new.html", map[string]any{
		"title":             "Catat Produksi Komponen",
		"active":            "components",
		"today":             timeutil.FormatDateISO(timeutil.Today(time.Now())),
		"componentOptions":  toComponentOptions(compOpts),
		"ingredientOptions": view.IngredientOptionRows(ingOpts),
		"selectedRecipe":    selectedRecipe,
		"plannedItems":      plannedItems,
		"extraLines":        extraLines,
		"form": model.FormData[model.CreateComponentProductionRequest]{
			Action: "/components",
			Data:   req,
			Errors: fe,
		},
	})
}

func (h *ComponentHandler) fail(w http.ResponseWriter, err error, message string) {
	h.Log.WithError(err).Error(message)
	http.Error(w, "Terjadi kesalahan pada server", http.StatusInternalServerError)
}
