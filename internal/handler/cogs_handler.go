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

type CogsHandler struct {
	Log                   *logrus.Logger
	Renderer              *web.Renderer
	CogsService           *service.CogsService
	MenuProductionService *service.MenuProductionService
	StockService          *service.StockService
}

func NewCogsHandler(
	log *logrus.Logger,
	renderer *web.Renderer,
	s *service.CogsService,
	menuProdSvc *service.MenuProductionService,
	stockSvc *service.StockService,
) *CogsHandler {
	return &CogsHandler{
		Log:                   log,
		Renderer:              renderer,
		CogsService:           s,
		MenuProductionService: menuProdSvc,
		StockService:          stockSvc,
	}
}

func (h *CogsHandler) Index(w http.ResponseWriter, r *http.Request) {
	now := time.Now()
	items, err := h.CogsService.ListMenuCogs(r.Context(), now)
	if err != nil {
		h.fail(w, err)
		return
	}

	h.Renderer.Render(w, "cogs/index.html", map[string]any{
		"title":  "HPP",
		"active": "cogs",
		"errors": nil,
		"asOf":   timeutil.FormatDateID(timeutil.Today(now)),
		"menus":  view.CogsMenus(items)})
}

func (h *CogsHandler) Show(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("menuID"), 10, 64)

	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	now := time.Now()
	item, err := h.CogsService.GetMenuCogs(r.Context(), id, now)
	if errors.Is(err, service.ErrMenuNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}

	menu, rows := view.CogsDetail(item)

	h.Renderer.Render(w, "cogs/show.html", map[string]any{
		"title":  "HPP",
		"active": "cogs",
		"errors": nil,
		"asOf":   timeutil.FormatDateID(timeutil.Today(now)),
		"menu":   menu,
		"rows":   rows})
}

func (h *CogsHandler) ActualIndex(w http.ResponseWriter, r *http.Request) {
	rows, err := h.MenuProductionService.ListMenuProductions(r.Context(), time.Now())
	if err != nil {
		h.fail(w, err)
		return
	}

	h.Renderer.Render(w, "cogs/actual_index.html", map[string]any{
		"title":       "HPP Aktual",
		"active":      "cogs",
		"productions": view.MenuProductionRows(rows),
	})
}

func (h *CogsHandler) ActualNewPage(w http.ResponseWriter, r *http.Request) {
	today := timeutil.FormatDateISO(timeutil.Today(time.Now()))
	prodDate := r.URL.Query().Get("production_date")
	if prodDate == "" {
		prodDate = today
	}
	target := r.URL.Query().Get("target_portions")

	req := model.CreateMenuProductionRequest{
		ProductionDate: prodDate,
		MenuID:         r.URL.Query().Get("menu_id"),
		TargetPortions: target,
		ActualPortions: target,
	}

	h.renderActualNewForm(w, r.Context(), req, nil)
}

func (h *CogsHandler) ActualCreate(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	req := model.CreateMenuProductionRequest{
		ProductionDate: r.PostForm.Get("production_date"),
		MenuID:         r.PostForm.Get("menu_id"),
		TargetPortions: r.PostForm.Get("target_portions"),
		ActualPortions: r.PostForm.Get("actual_portions"),
		Note:           r.PostForm.Get("note"),
		Item:           r.PostForm["item"],
		Quantity:       r.PostForm["quantity"],
	}

	id, fe, err := h.MenuProductionService.RecordMenuProduction(r.Context(), req, time.Now())
	if err != nil {
		h.fail(w, err)
		return
	}
	if fe != nil {
		h.renderActualNewForm(w, r.Context(), req, fe)
		return
	}

	http.Redirect(w, r, fmt.Sprintf("/cogs/actual/%d", id), http.StatusSeeOther)
}

func (h *CogsHandler) ActualShow(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	detail, err := h.MenuProductionService.GetMenuProductionDetail(r.Context(), id, time.Now())
	if errors.Is(err, service.ErrMenuProductionNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		h.fail(w, err)
		return
	}

	rows := view.MenuProductionRows([]model.MenuProductionSummary{detail.Summary})
	usages := view.MaterialUsageViews(detail.Usages, detail.Summary.TotalCost)

	h.Renderer.Render(w, "cogs/actual_show.html", map[string]any{
		"title":      "Detail HPP Aktual",
		"active":     "cogs",
		"production": rows[0],
		"usages":     usages,
	})
}

func (h *CogsHandler) renderActualNewForm(w http.ResponseWriter, ctx context.Context, req model.CreateMenuProductionRequest, fe validator.ValidatorErrors) {
	menuOpts, err := h.MenuProductionService.ListMenuOptions(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}
	ingOpts, err := h.StockService.ListIngredientOptions(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}
	compOpts, err := h.StockService.ListComponentOptions(ctx)
	if err != nil {
		h.fail(w, err)
		return
	}

	var selectedMenu *model.ComponentRecipeOption
	var plannedItems []model.ProductionPlannedItem
	var extraLines []ExtraUsageLine

	if menuID, err := strconv.ParseInt(req.MenuID, 10, 64); err == nil && menuID > 0 {
		menu, planned, portions, err := h.MenuProductionService.PreviewMenuProduction(ctx, menuID, req.TargetPortions)
		if err != nil {
			h.fail(w, err)
			return
		}
		if menu != nil {
			selectedMenu = menu
			if req.TargetPortions == "" {
				req.TargetPortions = strconv.Itoa(portions)
			}
			if req.ActualPortions == "" {
				req.ActualPortions = strconv.Itoa(portions)
			}
			plannedItems, extraLines = mergePlannedAndExtraLines(planned, req.Item, req.Quantity)
		}
	} else {
		_, extraLines = mergePlannedAndExtraLines(nil, req.Item, req.Quantity)
	}
	extraLines = padExtraLines(extraLines, 2)

	h.Renderer.Render(w, "cogs/actual_new.html", map[string]any{
		"title":             "Catat Produksi Menu & HPP Aktual",
		"active":            "cogs",
		"today":             timeutil.FormatDateISO(timeutil.Today(time.Now())),
		"menuOptions":       menuOpts,
		"ingredientOptions": view.IngredientOptionRows(ingOpts),
		"componentOptions":  toComponentOptions(compOpts),
		"selectedMenu":      selectedMenu,
		"plannedItems":      plannedItems,
		"extraLines":        extraLines,
		"form": model.FormData[model.CreateMenuProductionRequest]{
			Action: "/cogs/actual",
			Data:   req,
			Errors: fe,
		},
	})
}

func (h *CogsHandler) fail(w http.ResponseWriter, err error) {
	h.Log.WithError(err).Error("cogs request failed")
	http.Error(w, "Terjadi kesalahan pada server", http.StatusInternalServerError)
}
