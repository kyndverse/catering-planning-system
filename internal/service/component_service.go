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

var ErrComponentProductionNotFound = errors.New("component production not found")

type ComponentService struct {
	Log                 *logrus.Logger
	DB                  *sql.DB
	StockRepository     *repository.StockRepository
	ComponentRepository *repository.ComponentRepository
}

func NewComponentService(log *logrus.Logger, db *sql.DB, stockRepo *repository.StockRepository, compRepo *repository.ComponentRepository) *ComponentService {
	return &ComponentService{
		Log:                 log,
		DB:                  db,
		StockRepository:     stockRepo,
		ComponentRepository: compRepo,
	}
}

func (s *ComponentService) ListComponentOverview(ctx context.Context) ([]model.ComponentStockSummary, []model.ComponentProductionSummary, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, err
	}
	defer tx.Rollback()

	stocks, err := s.StockRepository.ListComponentStocks(tx, "")
	if err != nil {
		return nil, nil, err
	}
	productions, err := s.ComponentRepository.ListComponentProductions(tx)
	if err != nil {
		return nil, nil, err
	}
	return stocks, productions, tx.Commit()
}

func (s *ComponentService) ListComponentOptions(ctx context.Context) ([]model.ComponentRecipeOption, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	opts, err := s.ComponentRepository.ListComponentRecipes(tx)
	if err != nil {
		return nil, err
	}
	return opts, tx.Commit()
}

func (s *ComponentService) PreviewComponentProduction(ctx context.Context, recipeID int64, targetQtyRaw string) (*model.ComponentRecipeOption, []model.ProductionPlannedItem, string, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, nil, "", err
	}
	defer tx.Rollback()

	rec, err := s.ComponentRepository.FindComponentRecipe(tx, recipeID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, "", nil
	}
	if err != nil {
		return nil, nil, "", err
	}

	targetQty := rec.YieldQty
	if q, ok := ParsePositiveQuantity(targetQtyRaw); ok {
		targetQty = q
	}

	directItems, err := s.ComponentRepository.ListDirectRecipeItems(tx, recipeID)
	if err != nil {
		return nil, nil, "", err
	}
	planned, err := ScaleRecipeItems(rec.YieldQty, targetQty, directItems)
	if err != nil {
		return nil, nil, "", err
	}
	if err := tx.Commit(); err != nil {
		return nil, nil, "", err
	}
	return rec, planned, targetQty, nil
}

func (s *ComponentService) RecordComponentProduction(ctx context.Context, req model.CreateComponentProductionRequest, now time.Time) (int64, validator.ValidatorErrors, error) {
	fe := validator.ValidatorErrors{}

	recipeID, err := strconv.ParseInt(strings.TrimSpace(req.RecipeID), 10, 64)
	if err != nil || recipeID <= 0 {
		fe["RecipeID"] = "Pilih resep komponen atau olahan"
	}

	prodDate, dErr := timeutil.ParseDateISO(req.ProductionDate)
	if dErr != nil {
		fe["ProductionDate"] = "Format tanggal produksi tidak valid"
	} else if prodDate.After(timeutil.Today(now)) {
		fe["ProductionDate"] = "Tanggal produksi tidak boleh setelah hari ini"
	}

	targetQty, tOK := ParsePositiveQuantity(req.TargetQty)
	if !tOK {
		fe["TargetQty"] = "Jumlah target harus angka lebih dari 0"
	}

	actualQty, aOK := ParsePositiveQuantity(req.ActualQty)
	if !aOK {
		fe["ActualQty"] = "Hasil aktual harus angka lebih dari 0"
	}

	note := strings.TrimSpace(req.Note)
	if len(note) > 300 {
		fe["Note"] = "Catatan maksimal 300 karakter"
	}

	inputs, itemErr := ParseMaterialUsageInputs(req.Item, req.Quantity)
	if itemErr != "" {
		fe["Items"] = itemErr
	} else {
		for _, in := range inputs {
			if in.Kind == UsageKindComponent && in.TargetID == recipeID {
				fe["Items"] = "Komponen tidak boleh menggunakan dirinya sendiri sebagai bahan"
				break
			}
		}
	}

	if len(fe) > 0 {
		return 0, fe, nil
	}

	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()

	_, err = s.ComponentRepository.LockComponentRecipe(tx, recipeID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, fieldError("RecipeID", "Resep komponen atau olahan tidak ditemukan"), nil
	}
	if err != nil {
		return 0, nil, err
	}

	compProdID, err := s.ComponentRepository.InsertComponentProduction(tx, recipeID, prodDate, targetQty, actualQty, note)
	if err != nil {
		return 0, nil, err
	}

	totalCostStr, userErr, err := AllocateMaterialsTx(
		tx, s.StockRepository, s.ComponentRepository,
		prodDate, prodDate, &compProdID, nil, inputs, note,
	)
	if err != nil {
		return 0, nil, err
	}
	if userErr != "" {
		return 0, fieldError("Items", userErr), nil
	}

	unitCostStr, err := ComputeUnitCost(totalCostStr, actualQty)
	if err != nil {
		return 0, nil, err
	}
	if err := s.ComponentRepository.UpdateComponentProductionCost(tx, compProdID, totalCostStr, unitCostStr); err != nil {
		return 0, nil, err
	}

	if err := tx.Commit(); err != nil {
		return 0, nil, err
	}
	return compProdID, nil, nil
}

func (s *ComponentService) GetComponentProductionDetail(ctx context.Context, id int64) (*model.ComponentProductionDetail, error) {
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	summary, err := s.ComponentRepository.FindComponentProduction(tx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrComponentProductionNotFound
	}
	if err != nil {
		return nil, err
	}

	usages, err := s.StockRepository.ListMaterialUsages(tx, repository.MaterialUsageFilter{
		ComponentProductionID: &id,
	})
	if err != nil {
		return nil, err
	}

	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return &model.ComponentProductionDetail{
		Summary: *summary,
		Usages:  usages,
	}, nil
}

// ComputeUnitCost computes exact unit cost = totalCost / actualQty using rational arithmetic.
func ComputeUnitCost(totalCost, actualQty string) (string, error) {
	tot, err := parseRat(totalCost)
	if err != nil || tot.Sign() < 0 {
		return "", errors.New("invalid total cost")
	}
	qty, err := parseRat(actualQty)
	if err != nil || qty.Sign() <= 0 {
		return "", errors.New("invalid actual quantity")
	}
	return FormatRatDecimal(new(big.Rat).Quo(tot, qty), 6), nil
}
