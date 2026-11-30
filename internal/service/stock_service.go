package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"golang-web/internal/model"
	"golang-web/internal/repository"
	"golang-web/internal/timeutil"
	"golang-web/internal/validator"
	"golang-web/internal/view"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const stockPageSize = 50

var stockQuantityPattern = regexp.MustCompile(`^\d{1,12}(\.\d{1,6})?$`)
var moneyPattern = regexp.MustCompile(`^\d{1,13}(\.\d{1,2})?$`)

type StockService struct {
	DB                  *sql.DB
	Validator           *validator.Validator
	StockRepository     *repository.StockRepository
	ComponentRepository *repository.ComponentRepository
}

func NewStockService(db *sql.DB, v *validator.Validator, r *repository.StockRepository, cr *repository.ComponentRepository) *StockService {
	return &StockService{DB: db, Validator: v, StockRepository: r, ComponentRepository: cr}
}

func ParsePositiveQuantity(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if !stockQuantityPattern.MatchString(s) {
		return "", false
	}
	v, ok := new(big.Rat).SetString(s)
	return s, ok && v.Sign() > 0
}

func ParseMoney(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if !moneyPattern.MatchString(s) {
		return "", false
	}
	v, ok := new(big.Rat).SetString(s)
	return s, ok && v.Sign() >= 0
}

func IsZeroMoney(s string) bool { v, ok := new(big.Rat).SetString(s); return ok && v.Sign() == 0 }

func SignedAdjustment(d, q string) (string, bool) {
	if d == "increase" {
		return q, true
	}
	if d == "decrease" {
		return "-" + q, true
	}
	return "", false
}

func NegateForUsage(q string) string { return "-" + q }

func (s *StockService) ListStocks(ctx context.Context, req model.SearchStockRequest) ([]model.StockRecord, int, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, e
	}
	defer tx.Rollback()
	rows, e := s.StockRepository.ListStocks(tx, strings.TrimSpace(req.Q))
	if e != nil {
		return nil, 0, e
	}
	n := 0
	for _, x := range rows {
		if view.IsNegative(x.StockQty) {
			n++
		}
	}
	return rows, n, tx.Commit()
}

func (s *StockService) ListComponentStocks(ctx context.Context, q string) ([]model.ComponentStockSummary, error) {
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := s.StockRepository.ListComponentStocks(tx, strings.TrimSpace(q))
	if e != nil {
		return nil, e
	}
	return rows, tx.Commit()
}

func (s *StockService) ListBatches(ctx context.Context, req model.SearchBatchRequest) ([]model.StockBatchRecord, validator.ValidatorErrors, error) {
	f := model.SearchBatchRequest{OnlyRemaining: req.OnlyRemaining}
	var ferr validator.ValidatorErrors
	if req.IngredientID != "" {
		if id, e := strconv.ParseInt(req.IngredientID, 10, 64); e == nil && id > 0 {
			f.IngredientID = req.IngredientID
		} else {
			ferr = filterError()
		}
	}
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, ferr, e
	}
	defer tx.Rollback()
	rows, e := s.StockRepository.ListBatches(tx, f)
	if e != nil {
		return nil, ferr, e
	}
	return rows, ferr, tx.Commit()
}

func (s *StockService) ListIngredientOptions(ctx context.Context) ([]model.IngredientOption, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	x, e := s.StockRepository.ListIngredientOptions(tx)
	if e != nil {
		return nil, e
	}
	return x, tx.Commit()
}

func (s *StockService) ListComponentOptions(ctx context.Context) ([]model.ComponentRecipeOption, error) {
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	x, e := s.StockRepository.ListComponentOptions(tx)
	if e != nil {
		return nil, e
	}
	return x, tx.Commit()
}

func filterError() validator.ValidatorErrors {
	return fieldError("Error", "Filter tidak valid dan diabaikan")
}

func (s *StockService) ListMovements(ctx context.Context, req model.SearchMovementRequest, now time.Time) ([]model.MovementRecord, int, int, validator.ValidatorErrors, error) {
	f := repository.MovementFilter{}
	var ferr validator.ValidatorErrors
	invalid := false
	if req.IngredientID != "" {
		if id, e := strconv.ParseInt(req.IngredientID, 10, 64); e == nil && id > 0 {
			f.IngredientID = req.IngredientID
		} else {
			invalid = true
		}
	}
	if req.Type != "" {
		if req.Type == "PURCHASE" || req.Type == "USAGE" || req.Type == "ADJUSTMENT" {
			f.Type = req.Type
		} else {
			invalid = true
		}
	}
	for _, p := range []struct {
		raw string
		dst *string
	}{{req.From, &f.From}, {req.To, &f.To}} {
		if p.raw != "" {
			if d, e := timeutil.ParseDateISO(p.raw); e == nil {
				*p.dst = timeutil.FormatDateISO(d)
			} else {
				invalid = true
			}
		}
	}
	if f.From != "" && f.To != "" && f.From > f.To {
		invalid = true
		f.From = ""
		f.To = ""
	}
	page := 1
	if req.Page != "" {
		if n, e := strconv.Atoi(req.Page); e == nil && n > 0 {
			page = n
		} else {
			invalid = true
		}
	}
	if invalid {
		ferr = filterError()
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, 0, 0, ferr, e
	}
	defer tx.Rollback()
	total, e := s.StockRepository.CountMovements(tx, f)
	if e != nil {
		return nil, 0, 0, ferr, e
	}
	pages := (total + stockPageSize - 1) / stockPageSize
	if pages < 1 {
		pages = 1
	}
	if page > pages {
		page = pages
	}
	rows, e := s.StockRepository.ListMovements(tx, f, stockPageSize, (page-1)*stockPageSize)
	if e != nil {
		return nil, 0, 0, ferr, e
	}
	return rows, page, pages, ferr, tx.Commit()
}

func parseStockDate(raw string, now time.Time) (time.Time, validator.ValidatorErrors) {
	d, e := timeutil.ParseDateISO(raw)
	if e != nil {
		return time.Time{}, fieldError("MovementDate", "Format tanggal tidak valid")
	}
	if d.After(timeutil.Today(now)) {
		return time.Time{}, fieldError("MovementDate", "Tanggal tidak boleh setelah hari ini")
	}
	return d, nil
}

func parseStockID(raw string) (int64, validator.ValidatorErrors) {
	id, e := strconv.ParseInt(raw, 10, 64)
	if e != nil || id <= 0 {
		return 0, fieldError("IngredientID", "Bahan baku tidak ditemukan")
	}
	return id, nil
}

func merge(a, b validator.ValidatorErrors) validator.ValidatorErrors {
	if a == nil {
		return b
	}
	for k, v := range b {
		a[k] = v
	}
	return a
}

func (s *StockService) validateBase(date, id, qty string, now time.Time) (time.Time, int64, string, validator.ValidatorErrors) {
	d, e := parseStockDate(date, now)
	x, ie := parseStockID(id)
	q, ok := ParsePositiveQuantity(qty)
	if !ok {
		ie = merge(ie, fieldError("Quantity", "Jumlah harus angka lebih dari 0 (maksimal 6 angka desimal)"))
	}
	return d, x, q, merge(e, ie)
}

func (s *StockService) RecordPurchase(ctx context.Context, r model.CreatePurchaseRequest, now time.Time) (*model.StockWriteResult, validator.ValidatorErrors, error) {
	d, id, q, fe := s.validateBase(r.MovementDate, r.IngredientID, r.Quantity, now)
	cost, ok := ParseMoney(r.TotalCost)
	if !ok {
		fe = merge(fe, fieldError("TotalCost", "Total harga harus angka 0 atau lebih (maksimal 2 angka desimal)"))
	}
	supplier := strings.TrimSpace(r.Supplier)
	if len(supplier) > 100 {
		fe = merge(fe, fieldError("Supplier", "Nama pemasok maksimal 100 karakter"))
	}
	note := strings.TrimSpace(r.Note)
	if len(note) > 200 {
		fe = merge(fe, fieldError("Note", "Catatan maksimal 200 karakter"))
	}
	if r.UpdatePrice == "1" && ok && IsZeroMoney(cost) {
		fe = merge(fe, fieldError("TotalCost", "Total harga harus lebih dari 0 untuk memperbarui harga acuan"))
	}
	if fe != nil {
		return nil, fe, nil
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, nil, e
	}
	defer tx.Rollback()
	_, e = s.StockRepository.LockIngredient(tx, id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, fieldError("IngredientID", "Bahan baku tidak ditemukan"), nil
	}
	if e != nil {
		return nil, nil, e
	}
	if r.UpdatePrice == "1" {
		exists, e := s.StockRepository.PriceExistsOnOrAfter(tx, id, d)
		if e != nil {
			return nil, nil, e
		}
		if exists {
			return nil, fieldError("UpdatePrice", "Sudah ada harga acuan pada atau setelah tanggal ini. Hapus centang \"Perbarui harga acuan\" atau pakai tanggal yang lebih baru."), nil
		}
	}
	if e = s.StockRepository.InsertPurchase(tx, id, d, q, cost, supplier, note); e != nil {
		return nil, nil, e
	}
	if r.UpdatePrice == "1" {
		if e = s.StockRepository.InsertPrice(tx, id, cost, q, d); e != nil {
			return nil, nil, e
		}
	}
	if e = tx.Commit(); e != nil {
		return nil, nil, e
	}
	return &model.StockWriteResult{IngredientID: id}, nil, nil
}

func (s *StockService) RecordUsage(ctx context.Context, r model.CreateUsageRequest, now time.Time) (*model.StockWriteResult, validator.ValidatorErrors, error) {
	d, fe := parseStockDate(r.MovementDate, now)
	p, pe := timeutil.ParseDateISO(r.ProductionDate)
	if pe != nil {
		fe = merge(fe, fieldError("ProductionDate", "Format tanggal tidak valid"))
	}

	rawTarget := strings.TrimSpace(r.Item)
	if rawTarget == "" && strings.TrimSpace(r.IngredientID) != "" {
		rawTarget = UsageKindIngredient + ":" + strings.TrimSpace(r.IngredientID)
	}
	kind, targetID, targetOK := ParseUsageTarget(rawTarget)
	if !targetOK {
		fe = merge(fe, fieldError("Item", "Pilih bahan baku atau komponen olahan"))
	}

	q, qOK := ParsePositiveQuantity(r.Quantity)
	if !qOK {
		fe = merge(fe, fieldError("Quantity", "Jumlah harus angka lebih dari 0 (maksimal 6 angka desimal)"))
	}

	note := strings.TrimSpace(r.Note)
	if len(note) > 200 {
		fe = merge(fe, fieldError("Note", "Catatan maksimal 200 karakter"))
	}
	if fe != nil {
		return nil, fe, nil
	}

	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, nil, e
	}
	defer tx.Rollback()

	_, userErr, e := allocateSingleMaterialTx(tx, s.StockRepository, s.ComponentRepository, d, p, nil, nil, MaterialUsageInput{
		Kind:     kind,
		TargetID: targetID,
		Quantity: q,
	}, note)
	if e != nil {
		return nil, nil, e
	}
	if userErr != "" {
		return nil, fieldError("Quantity", userErr), nil
	}
	if e = tx.Commit(); e != nil {
		return nil, nil, e
	}

	res := &model.StockWriteResult{}
	if kind == UsageKindIngredient {
		res.IngredientID = targetID
	} else {
		res.ComponentRecipeID = targetID
	}
	return res, nil, nil
}

func (s *StockService) RecordAdjustment(ctx context.Context, r model.CreateAdjustmentRequest, now time.Time) (*model.StockWriteResult, validator.ValidatorErrors, error) {
	d, id, q, fe := s.validateBase(r.MovementDate, r.IngredientID, r.Quantity, now)
	if r.Direction != "increase" && r.Direction != "decrease" {
		fe = merge(fe, fieldError("Direction", "Pilih jenis koreksi"))
	}
	note := strings.TrimSpace(r.Note)
	if note == "" {
		fe = merge(fe, fieldError("Note", "Alasan koreksi wajib diisi"))
	}
	if len(note) > 500 {
		fe = merge(fe, fieldError("Note", "Catatan maksimal 500 karakter"))
	}
	if fe != nil {
		return nil, fe, nil
	}

	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return nil, nil, e
	}
	defer tx.Rollback()

	ing, e := s.StockRepository.LockIngredient(tx, id)
	if errors.Is(e, sql.ErrNoRows) {
		return nil, fieldError("IngredientID", "Bahan baku tidak ditemukan"), nil
	}
	if e != nil {
		return nil, nil, e
	}

	if r.Direction == "increase" {
		unitPriceStr, _, e := s.StockRepository.FindLatestPricePerBase(tx, id, d)
		if e != nil {
			return nil, nil, e
		}
		qRat, _ := parseRat(q)
		uRat, _ := parseRat(unitPriceStr)
		totCostStr := FormatRatDecimal(new(big.Rat).Mul(qRat, uRat), 2)
		if e = s.StockRepository.InsertAdjustmentIncrease(tx, id, d, q, unitPriceStr, totCostStr, note); e != nil {
			return nil, nil, e
		}
	} else {
		batches, e := s.StockRepository.LockIngredientBatches(tx, id)
		if e != nil {
			return nil, nil, e
		}
		allocs, totalCost, e := runFIFOForStock(batches, q)
		if e != nil {
			var ie *InsufficientStockError
			if errors.As(e, &ie) {
				return nil, fieldError("Quantity", fmt.Sprintf(
					"Stok %s tidak mencukupi untuk dikurangi (tersedia %s %s, pengurangan %s %s)",
					ing.Name, view.FormatQuantity(ie.Available), ing.BaseUnit, view.FormatQuantity(ie.Requested), ing.BaseUnit,
				)), nil
			}
			return nil, nil, e
		}
		for _, a := range allocs {
			if e = s.StockRepository.DeductBatch(tx, a.BatchID, a.NewRemaining); e != nil {
				return nil, nil, e
			}
		}
		if e = s.StockRepository.InsertAdjustmentDecrease(tx, id, d, "-"+q, totalCost, note); e != nil {
			return nil, nil, e
		}
	}

	if e = tx.Commit(); e != nil {
		return nil, nil, e
	}
	return &model.StockWriteResult{IngredientID: id}, nil, nil
}
