package config

import (
	"database/sql"

	"golang-web/internal/handler"
	"golang-web/internal/repository"
	"golang-web/internal/router"
	"golang-web/internal/service"
	"golang-web/internal/validator"
	"golang-web/web"

	"github.com/go-chi/chi/v5"
	"github.com/go-playground/form/v4"
	"github.com/sirupsen/logrus"
)

type BootstrapConfig struct {
	App       chi.Router
	Logger    *logrus.Logger
	Decoder   *form.Decoder
	Validator *validator.Validator
	DB        *sql.DB
}

func Bootstrap(config *BootstrapConfig) {
	// setup repo
	ingredientRepo := repository.NewIngredientRepository(config.Logger)
	ingredientPriceRepo := repository.NewIngredientPriceRepository(config.Logger)
	recipeRepo := repository.NewRecipesRepository(config.Logger)
	orderRepo := repository.NewOrderRepository(config.Logger)
	productionRepo := repository.NewProductionRepository(config.Logger)
	stockRepo := repository.NewStockRepository(config.Logger)
	componentRepo := repository.NewComponentRepository(config.Logger)
	menuProductionRepo := repository.NewMenuProductionRepository(config.Logger)
	cogsRepo := repository.NewCogsRepository(config.Logger)
	usageReportRepo := repository.NewUsageReportRepository(config.Logger)

	// setup service
	ingredientService := service.NewIngredientService(config.Logger, config.DB, config.Validator, ingredientRepo, ingredientPriceRepo)
	recipeService := service.NewRecipesService(config.Logger, config.DB, config.Validator, recipeRepo)
	orderService := service.NewOrdersService(config.Logger, config.DB, config.Validator, orderRepo)
	productionService := service.NewProductionService(config.Logger, config.DB, productionRepo, orderRepo)
	stockService := service.NewStockService(config.DB, config.Validator, stockRepo, componentRepo)
	componentService := service.NewComponentService(config.Logger, config.DB, stockRepo, componentRepo)
	menuProductionService := service.NewMenuProductionService(config.Logger, config.DB, stockRepo, componentRepo, menuProductionRepo)
	cogsService := service.NewCogsService(config.Logger, config.DB, cogsRepo)
	usageReportService := service.NewUsageReportService(config.Logger, config.DB, usageReportRepo, orderRepo, stockRepo)

	// setup handler
	renderer := web.NewRenderer()
	pageHandler := handler.NewPageHandler(renderer, ingredientService, recipeService)
	ingredientHandler := handler.NewIngredientHandler(config.Logger, renderer, config.Decoder, ingredientService)
	recipeHandler := handler.NewRecipesHandler(config.Logger, renderer, config.Decoder, recipeService, ingredientService)
	orderHandler := handler.NewOrderHandler(config.Logger, renderer, config.Decoder, orderService)
	productionHandler := handler.NewProductionHandler(config.Logger, renderer, productionService)
	stockHandler := handler.NewStockHandler(config.Logger, renderer, config.Decoder, stockService)
	componentHandler := handler.NewComponentHandler(config.Logger, renderer, componentService, stockService)
	cogsHandler := handler.NewCogsHandler(config.Logger, renderer, cogsService, menuProductionService, stockService)
	usageReportHandler := handler.NewUsageReportHandler(config.Logger, renderer, usageReportService)

	// setup route
	routeConfig := &router.RouteConfig{
		App:                config.App,
		PageHandler:        pageHandler,
		IngredientHandler:  ingredientHandler,
		RecipeHandler:      recipeHandler,
		OrderHandler:       orderHandler,
		ProductionHandler:  productionHandler,
		StockHandler:       stockHandler,
		ComponentHandler:   componentHandler,
		CogsHandler:        cogsHandler,
		UsageReportHandler: usageReportHandler,
	}

	routeConfig.Setup()
}
