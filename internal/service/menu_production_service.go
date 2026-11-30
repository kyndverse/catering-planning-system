package service

import (
	"context"
	"database/sql"
	"errors"
	"golang-web/internal/model"
	"golang-web/internal/repository"
	"golang-web/internal/timeutil"
	"golang-web/internal/validator"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

var ErrMenuProductionNotFound = errors.New("menu production not found")

type MenuProductionService struct {
	Log                      *logrus.Logger
	DB                       *sql.DB
	StockRepository          *repository.StockRepository
	ComponentRepository      *repository.ComponentRepository
	MenuProductionRepository *repository.MenuProductionRepository
}

func NewMenuProductionService(
	log *logrus.Logger,
	db *sql.DB,
	stockRepo *repository.StockRepository,
	compRepo *repository.ComponentRepository,
	menuProdRepo *repository.MenuProductionRepository,
) *MenuProductionService {
	return &MenuProductionService{
		Log:                      log,
		DB:                       db,
		StockRepository:          stockRepo,
		ComponentRepository:      compRepo,
		MenuProductionRepository: menuProdRepo,
	}
}

func (s *MenuProductionService) ListMenuProductions(ctx context.Context, now time.Time) ([]model.MenuProductionSummary, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	rows, err := s.MenuProductionRepository.ListMenuProductions(tx, timeutil.Today(now))
	if err != nil {
		return nil, err
	}
	return rows, tx.Commit()
}

func (s *MenuProductionService) ListMenuOptions(ctx context.Context) ([]model.MenuOption, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	opts, err := s.MenuProductionRepository.ListMenuOptions(tx)
	if err != nil {
		return nil, err
	}
	return opts, tx.Commit()
}

func (s *MenuProductionService) PreviewMenuProduction(ctx context.Context, menuID int64, targetPortionsRaw string) (*model.ComponentRecipeOption, []model.ProductionPlannedItem, int, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, 0, err
	}
	defer tx.Rollback()

	menu, err := s.MenuProductionRepository.FindMenuRecipe(tx, menuID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, 0, nil
	}
	if err != nil {
		return nil, nil, 0, err
	}

	portions := 1
	if p, ok := parsePortions(targetPortionsRaw); ok {
		portions = p
	}

	directItems, err := s.ComponentRepository.ListDirectRecipeItems(tx, menuID)
	if err != nil {
		return nil, nil, 0, err
	}

	planned, err := ScaleRecipeItems(menu.YieldQty, strconv.Itoa(portions), directItems)
	if err != nil {
		return nil, nil, 0, err
	}

	if err := tx.Commit(); err != nil {
		return nil, nil, 0, err
	}
	return menu, planned, portions, nil
}

func (s *MenuProductionService) RecordMenuProduction(ctx context.Context, req model.CreateMenuProductionRequest, now time.Time) (int64, validator.ValidatorErrors, error) {
	fe := validator.ValidatorErrors{}

	menuID, err := strconv.ParseInt(strings.TrimSpace(req.MenuID), 10, 64)
	if err != nil || menuID <= 0 {
		fe["MenuID"] = "Pilih menu yang diproduksi"
	}

	prodDate, dErr := timeutil.ParseDateISO(req.ProductionDate)
	if dErr != nil {
		fe["ProductionDate"] = "Format tanggal produksi tidak valid"
	} else if prodDate.After(timeutil.Today(now)) {
		fe["ProductionDate"] = "Tanggal produksi tidak boleh setelah hari ini"
	}

	targetPortions, tpOK := parsePortions(req.TargetPortions)
	if !tpOK {
		fe["TargetPortions"] = "Target porsi harus bilangan bulat antara 1 dan 100.000"
	}

	actualPortions, apOK := parsePortions(req.ActualPortions)
	if !apOK {
		fe["ActualPortions"] = "Porsi aktual harus bilangan bulat antara 1 dan 100.000"
	}

	note := strings.TrimSpace(req.Note)
	if len(note) > 300 {
		fe["Note"] = "Catatan maksimal 300 karakter"
	}

	inputs, itemErr := ParseMaterialUsageInputs(req.Item, req.Quantity)
	if itemErr != "" {
		fe["Items"] = itemErr
	}

	if len(fe) > 0 {
		return 0, fe, nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()

	_, err = s.MenuProductionRepository.FindMenuRecipe(tx, menuID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fieldError("MenuID", "Menu tidak ditemukan"), nil
	}
	if err != nil {
		return 0, nil, err
	}

	menuProdID, err := s.MenuProductionRepository.InsertMenuProduction(tx, prodDate, menuID, targetPortions, actualPortions, note)
	if err != nil {
		return 0, nil, err
	}

	totalCostStr, userErr, err := AllocateMaterialsTx(
		tx, s.StockRepository, s.ComponentRepository,
		prodDate, prodDate, nil, &menuProdID, inputs, note,
	)
	if err != nil {
		return 0, nil, err
	}
	if userErr != "" {
		return 0, fieldError("Items", userErr), nil
	}

	hppStr, err := ComputeActualHppPerPortion(totalCostStr, actualPortions)
	if err != nil {
		return 0, nil, err
	}

	if err := s.MenuProductionRepository.UpdateMenuProductionCost(tx, menuProdID, totalCostStr, hppStr); err != nil {
		return 0, nil, err
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return menuProdID, nil, nil
}

func (s *MenuProductionService) GetMenuProductionDetail(ctx context.Context, id int64, now time.Time) (*model.MenuProductionDetail, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	summary, err := s.MenuProductionRepository.FindMenuProduction(tx, id, timeutil.Today(now))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrMenuProductionNotFound
	}
	if err != nil {
		return nil, err
	}

	usages, err := s.StockRepository.ListMaterialUsages(tx, repository.MaterialUsageFilter{
		MenuProductionID: &id,
	})
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.MenuProductionDetail{
		Summary: *summary,
		Usages:  usages,
	}, nil
}

// ComputeActualHppPerPortion divides total actual FIFO cost by actual portions produced.
func ComputeActualHppPerPortion(totalCost string, actualPortions int) (string, error) {
	if actualPortions <= 0 {
		return "", errors.New("actual portions must be positive")
	}
	tot, err := parseRat(totalCost)
	if err != nil || tot.Sign() < 0 {
		return "", errors.New("invalid total cost")
	}
	hpp := new(big.Rat).Quo(tot, big.NewRat(int64(actualPortions), 1))
	return FormatRatDecimal(hpp, 2), nil
}
