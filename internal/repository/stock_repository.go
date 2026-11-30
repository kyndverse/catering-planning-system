package repository

import (
	"database/sql"
	"golang-web/internal/model"
	"strconv"
	"strings"
	"time"

	"github.com/sirupsen/logrus"
)

type MaterialUsageFilter struct {
	ComponentProductionID *int64
	MenuProductionID      *int64
	ProductionDate        *time.Time
}

type MovementFilter struct {
	IngredientID, Type, From, To string
}

type StockRepository struct {
	Log *logrus.Logger
}

func NewStockRepository(logger *logrus.Logger) *StockRepository {
	return &StockRepository{
		Log: logger,
	}
}

func (r *StockRepository) ListStocks(tx *sql.Tx, q string) ([]model.StockRecord, error) {
	query := `
		WITH batch_agg AS (
			SELECT ingredient_id,
			       COALESCE(SUM(remaining_qty), 0) AS stock_qty,
			       COUNT(*) FILTER (WHERE remaining_qty > 0) AS active_batches
			FROM stock_batches
			GROUP BY ingredient_id
		), mov_agg AS (
			SELECT ingredient_id, MAX(movement_date) AS last_movement
			FROM stock_movements
			GROUP BY ingredient_id
		)
		SELECT i.id,
		       i.name,
		       i.base_unit,
		       i.purchase_unit,
		       i.base_qty_per_purchase_unit::text,
		       COALESCE(b.stock_qty, 0)::text,
		       COALESCE(b.active_batches, 0),
		       m.last_movement
		FROM ingredients i
		LEFT JOIN batch_agg b ON b.ingredient_id = i.id
		LEFT JOIN mov_agg m ON m.ingredient_id = i.id
		WHERE ($1::text = '' OR strpos(lower(i.name), lower($1::text)) > 0)
		ORDER BY i.name
	`
	rows, e := tx.Query(query, q)
	if e != nil {
		return nil, e
	}
	defer rows.Close()

	out := []model.StockRecord{}
	for rows.Next() {
		var v model.StockRecord
		var d sql.NullTime
		if e = rows.Scan(&v.IngredientID, &v.Name, &v.BaseUnit, &v.PurchaseUnit, &v.BaseQtyPerPurchaseUnit, &v.StockQty, &v.ActiveBatches, &d); e != nil {
			return nil, e
		}
		if d.Valid {
			v.LastMovement = &d.Time
		}
		out = append(out, v)
	}

	return out, rows.Err()
}

func (r *StockRepository) ListComponentStocks(tx *sql.Tx, q string) ([]model.ComponentStockSummary, error) {
	query := `
		SELECT rec.id,
		       rec.name,
		       rec.type,
		       rec.yield_qty::text,
		       rec.yield_unit,
		       COALESCE(SUM(cp.remaining_qty), 0)::text AS stock_qty,
		       COALESCE(
		         CASE WHEN SUM(cp.remaining_qty) > 0
		           THEN ROUND(SUM(cp.remaining_qty * cp.unit_cost) / SUM(cp.remaining_qty), 2)
		           ELSE 0
		         END,
		         0
		       )::text AS avg_unit_cost,
		       COUNT(cp.id) FILTER (WHERE cp.remaining_qty > 0) AS active_batches,
		       MAX(cp.production_date) AS last_production
		FROM recipes rec
		LEFT JOIN component_productions cp ON cp.recipe_id = rec.id
		WHERE rec.type IN ('COMPONENT', 'PREPARED')
		  AND ($1::text = '' OR strpos(lower(rec.name), lower($1::text)) > 0)
		GROUP BY rec.id, rec.name, rec.type, rec.yield_qty, rec.yield_unit
		ORDER BY rec.name
	`
	rows, err := tx.Query(query, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []model.ComponentStockSummary{}
	for rows.Next() {
		var v model.ComponentStockSummary
		var last sql.NullTime
		if err := rows.Scan(&v.RecipeID, &v.RecipeName, &v.Type, &v.YieldQty, &v.YieldUnit, &v.StockQty, &v.AvgUnitCost, &v.ActiveBatches, &last); err != nil {
			return nil, err
		}
		if last.Valid {
			v.LastProduction = &last.Time
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *StockRepository) ListIngredientOptions(tx *sql.Tx) ([]model.IngredientOption, error) {
	query := `
		SELECT i.id,
		       i.name,
		       i.base_unit,
		       i.purchase_unit,
		       i.base_qty_per_purchase_unit::text,
		       COALESCE(SUM(sb.remaining_qty), 0)::text
		FROM ingredients i
		LEFT JOIN stock_batches sb ON sb.ingredient_id = i.id
		GROUP BY i.id
		ORDER BY i.name
	`
	rows, e := tx.Query(query)
	if e != nil {
		return nil, e
	}
	defer rows.Close()

	out := []model.IngredientOption{}
	for rows.Next() {
		var v model.IngredientOption
		if e = rows.Scan(&v.ID, &v.Name, &v.BaseUnit, &v.PurchaseUnit, &v.BaseQtyPerPurchaseUnit, &v.StockQty); e != nil {
			return nil, e
		}
		out = append(out, v)
	}

	return out, rows.Err()
}

func (r *StockRepository) ListComponentOptions(tx *sql.Tx) ([]model.ComponentRecipeOption, error) {
	query := `
		SELECT rec.id,
		       rec.name,
		       rec.type,
		       rec.yield_qty::text,
		       rec.yield_unit,
		       COALESCE(SUM(cp.remaining_qty), 0)::text AS stock_qty
		FROM recipes rec
		LEFT JOIN component_productions cp ON cp.recipe_id = rec.id
		WHERE rec.type IN ('COMPONENT', 'PREPARED')
		GROUP BY rec.id, rec.name, rec.type, rec.yield_qty, rec.yield_unit
		ORDER BY rec.name
	`
	rows, err := tx.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ComponentRecipeOption
	for rows.Next() {
		var v model.ComponentRecipeOption
		if err := rows.Scan(&v.ID, &v.Name, &v.Type, &v.YieldQty, &v.YieldUnit, &v.StockQty); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *StockRepository) ListBatches(tx *sql.Tx, f model.SearchBatchRequest) ([]model.StockBatchRecord, error) {
	onlyRemaining := f.OnlyRemaining == "1"
	query := `
		SELECT sb.id,
		       sb.ingredient_id,
		       i.name,
		       i.base_unit,
		       i.purchase_unit,
		       i.base_qty_per_purchase_unit::text,
		       sb.received_date,
		       COALESCE(sb.supplier, ''),
		       sb.initial_qty::text,
		       sb.remaining_qty::text,
		       sb.unit_cost::text,
		       sb.total_cost::text,
		       COALESCE(sb.note, '')
		FROM stock_batches sb
		JOIN ingredients i ON i.id = sb.ingredient_id
		WHERE ($1::text = '' OR sb.ingredient_id = NULLIF($1::text, '')::int)
		  AND ($2::boolean = false OR sb.remaining_qty > 0)
		ORDER BY sb.received_date ASC, sb.id ASC
	`
	rows, err := tx.Query(query, f.IngredientID, onlyRemaining)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.StockBatchRecord
	for rows.Next() {
		var v model.StockBatchRecord
		if err := rows.Scan(
			&v.ID, &v.IngredientID, &v.IngredientName, &v.BaseUnit, &v.PurchaseUnit, &v.BaseQtyPerPurchaseUnit,
			&v.ReceivedDate, &v.Supplier, &v.InitialQty, &v.RemainingQty, &v.UnitCost, &v.TotalCost, &v.Note,
		); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *StockRepository) LockIngredient(tx *sql.Tx, id int64) (*model.IngredientOption, error) {
	v := new(model.IngredientOption)
	e := tx.QueryRow(`SELECT id,name,base_unit,purchase_unit,base_qty_per_purchase_unit::text FROM ingredients WHERE id=$1 FOR UPDATE`, id).Scan(&v.ID, &v.Name, &v.BaseUnit, &v.PurchaseUnit, &v.BaseQtyPerPurchaseUnit)
	return v, e
}

func (r *StockRepository) LockIngredientBatches(tx *sql.Tx, ingredientID int64) ([]model.StockBatchRecord, error) {
	query := `
		SELECT id, received_date, initial_qty::text, remaining_qty::text, unit_cost::text, total_cost::text
		FROM stock_batches
		WHERE ingredient_id = $1 AND remaining_qty > 0
		ORDER BY received_date ASC, id ASC
		FOR UPDATE
	`
	rows, err := tx.Query(query, ingredientID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.StockBatchRecord
	for rows.Next() {
		var v model.StockBatchRecord
		if err := rows.Scan(&v.ID, &v.ReceivedDate, &v.InitialQty, &v.RemainingQty, &v.UnitCost, &v.TotalCost); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *StockRepository) DeductBatch(tx *sql.Tx, batchID int64, newRemaining string) error {
	_, err := tx.Exec(`UPDATE stock_batches SET remaining_qty = $2::numeric WHERE id = $1`, batchID, newRemaining)
	return err
}

func (r *StockRepository) InsertPurchase(tx *sql.Tx, id int64, d time.Time, q, c, supplier, n string) error {
	var movID int64
	var baseQty string
	err := tx.QueryRow(
		`INSERT INTO stock_movements (ingredient_id,movement_date,type,quantity,total_cost,note)
		 SELECT i.id,$2::date,'PURCHASE',$3::numeric*i.base_qty_per_purchase_unit,$4::numeric,NULLIF($5::text,'')
		 FROM ingredients i WHERE i.id=$1
		 RETURNING id, quantity::text`,
		id, d, q, c, n,
	).Scan(&movID, &baseQty)
	if err != nil {
		return err
	}

	_, err = tx.Exec(
		`INSERT INTO stock_batches (stock_movement_id, ingredient_id, received_date, supplier, initial_qty, remaining_qty, total_cost, unit_cost, note)
		 VALUES ($1, $2, $3::date, NULLIF($4::text, ''), $5::numeric, $5::numeric, $6::numeric, ROUND($6::numeric / $5::numeric, 6), NULLIF($7::text, ''))`,
		movID, id, d, supplier, baseQty, c, n,
	)
	return err
}

func (r *StockRepository) InsertUsageMovement(tx *sql.Tx, id int64, d time.Time, negativeQty string, p time.Time, cost, n string) (int64, error) {
	var movID int64
	err := tx.QueryRow(
		`INSERT INTO stock_movements (ingredient_id,movement_date,type,quantity,total_cost,production_date,note)
		 VALUES ($1,$2::date,'USAGE',$3::numeric,$4::numeric,$5::date,NULLIF($6::text,''))
		 RETURNING id`,
		id, d, negativeQty, cost, p, n,
	).Scan(&movID)
	return movID, err
}

func (r *StockRepository) InsertAdjustmentDecrease(tx *sql.Tx, id int64, d time.Time, negativeQty, cost, n string) error {
	_, err := tx.Exec(
		`INSERT INTO stock_movements (ingredient_id,movement_date,type,quantity,total_cost,note)
		 VALUES ($1,$2::date,'ADJUSTMENT',$3::numeric,$4::numeric,NULLIF($5::text,''))`,
		id, d, negativeQty, cost, n,
	)
	return err
}

func (r *StockRepository) InsertAdjustmentIncrease(tx *sql.Tx, id int64, d time.Time, qty, unitCost, totalCost, n string) error {
	var movID int64
	err := tx.QueryRow(
		`INSERT INTO stock_movements (ingredient_id,movement_date,type,quantity,total_cost,note)
		 VALUES ($1,$2::date,'ADJUSTMENT',$3::numeric,$4::numeric,NULLIF($5::text,''))
		 RETURNING id`,
		id, d, qty, totalCost, n,
	).Scan(&movID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(
		`INSERT INTO stock_batches (stock_movement_id, ingredient_id, received_date, supplier, initial_qty, remaining_qty, total_cost, unit_cost, note)
		 VALUES ($1, $2, $3::date, NULL, $4::numeric, $4::numeric, $5::numeric, $6::numeric, NULLIF($7::text, ''))`,
		movID, id, d, qty, totalCost, unitCost, n,
	)
	return err
}

func (r *StockRepository) FindLatestPricePerBase(tx *sql.Tx, ingredientID int64, asOf time.Time) (string, bool, error) {
	var p string
	err := tx.QueryRow(
		`SELECT ROUND(ip.price_per_purchase_unit / i.base_qty_per_purchase_unit, 6)::text
		 FROM ingredient_prices ip
		 JOIN ingredients i ON i.id = ip.ingredient_id
		 WHERE ip.ingredient_id = $1 AND ip.effective_from <= $2::date
		 ORDER BY ip.effective_from DESC
		 LIMIT 1`,
		ingredientID, asOf,
	).Scan(&p)
	if err == sql.ErrNoRows {
		return "0", false, nil
	}
	if err != nil {
		return "0", false, err
	}
	return p, true, nil
}

func (r *StockRepository) InsertMaterialUsage(
	tx *sql.Tx,
	usageDate, productionDate time.Time,
	ingredientID, componentRecipeID, componentProdID, menuProdID, stockMovementID *int64,
	quantity, totalCost, note string,
) (int64, error) {
	var id int64
	err := tx.QueryRow(
		`INSERT INTO material_usages (
			usage_date, production_date, ingredient_id, component_recipe_id,
			component_production_id, menu_production_id, stock_movement_id,
			quantity, total_cost, note
		) VALUES ($1::date, $2::date, $3, $4, $5, $6, $7, $8::numeric, $9::numeric, NULLIF($10::text, ''))
		RETURNING id`,
		usageDate, productionDate, ingredientID, componentRecipeID,
		componentProdID, menuProdID, stockMovementID,
		quantity, totalCost, note,
	).Scan(&id)
	return id, err
}

func (r *StockRepository) InsertBatchAllocation(tx *sql.Tx, usageID, batchID int64, qtyTaken, cost string) error {
	_, err := tx.Exec(
		`INSERT INTO batch_allocations (material_usage_id, stock_batch_id, qty_taken, cost)
		 VALUES ($1, $2, $3::numeric, $4::numeric)`,
		usageID, batchID, qtyTaken, cost,
	)
	return err
}

func (r *StockRepository) PriceExistsOnOrAfter(tx *sql.Tx, id int64, d time.Time) (bool, error) {
	var x bool
	e := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM ingredient_prices WHERE ingredient_id=$1 AND effective_from >= $2::date)`, id, d).Scan(&x)
	return x, e
}

func (r *StockRepository) InsertPrice(tx *sql.Tx, id int64, c, q string, d time.Time) error {
	_, e := tx.Exec(`INSERT INTO ingredient_prices (ingredient_id,price_per_purchase_unit,effective_from) VALUES ($1,ROUND($2::numeric/$3::numeric,2),$4::date)`, id, c, q, d)
	return e
}

func movementWhere(f MovementFilter) string {
	return ` WHERE ($1::text='' OR m.ingredient_id=$1::int) AND ($2::text='' OR m.type=$2::text) AND ($3::text='' OR m.movement_date >= $3::date) AND ($4::text='' OR m.movement_date <= $4::date)`
}

func (r *StockRepository) ListMovements(tx *sql.Tx, f MovementFilter, l, o int) ([]model.MovementRecord, error) {
	q := `SELECT m.movement_date,i.name,m.type,m.quantity::text,i.base_unit,i.purchase_unit,i.base_qty_per_purchase_unit::text,m.production_date,COALESCE(m.total_cost, mu.total_cost)::text,COALESCE(m.note,'')
	      FROM stock_movements m
	      JOIN ingredients i ON i.id=m.ingredient_id
	      LEFT JOIN material_usages mu ON mu.stock_movement_id=m.id` + movementWhere(f) + ` ORDER BY m.movement_date DESC,m.id DESC LIMIT $5 OFFSET $6`
	rows, e := tx.Query(q, f.IngredientID, f.Type, f.From, f.To, l, o)
	if e != nil {
		return nil, e
	}
	defer rows.Close()

	out := []model.MovementRecord{}
	for rows.Next() {
		var v model.MovementRecord
		var pd sql.NullTime
		var cost sql.NullString
		if e = rows.Scan(&v.Date, &v.IngredientName, &v.Type, &v.Quantity, &v.BaseUnit, &v.PurchaseUnit, &v.BaseQtyPerPurchaseUnit, &pd, &cost, &v.Note); e != nil {
			return nil, e
		}
		if pd.Valid {
			v.ProductionDate = &pd.Time
		}
		if cost.Valid {
			x := cost.String
			v.TotalCost = &x
		}
		out = append(out, v)
	}

	return out, rows.Err()
}

func (r *StockRepository) CountMovements(tx *sql.Tx, f MovementFilter) (int, error) {
	var n int
	e := tx.QueryRow(`SELECT COUNT(*) FROM stock_movements m`+movementWhere(f), f.IngredientID, f.Type, f.From, f.To).Scan(&n)
	return n, e
}

func (r *StockRepository) ListMaterialUsages(tx *sql.Tx, f MaterialUsageFilter) ([]model.MaterialUsageDetail, error) {
	query := `
		SELECT mu.id,
		       mu.usage_date,
		       mu.production_date,
		       CASE WHEN mu.component_recipe_id IS NOT NULL THEN 'component' ELSE 'ingredient' END AS kind,
		       COALESCE(cr.name, i.name) AS item_name,
		       COALESCE(cr.yield_unit, i.base_unit) AS unit,
		       mu.quantity::text,
		       mu.total_cost::text,
		       CASE
		         WHEN mu.component_production_id IS NOT NULL THEN 'Produksi Komponen: ' || cpr.name
		         WHEN mu.menu_production_id IS NOT NULL THEN 'Produksi Menu: ' || mpr.name
		         ELSE 'Pemakaian Langsung'
		       END AS source_label,
		       COALESCE(mu.note, '')
		FROM material_usages mu
		LEFT JOIN ingredients i ON i.id = mu.ingredient_id
		LEFT JOIN recipes cr ON cr.id = mu.component_recipe_id
		LEFT JOIN component_productions cp ON cp.id = mu.component_production_id
		LEFT JOIN recipes cpr ON cpr.id = cp.recipe_id
		LEFT JOIN menu_productions mp ON mp.id = mu.menu_production_id
		LEFT JOIN recipes mpr ON mpr.id = mp.menu_id
		WHERE ($1::bigint IS NULL OR mu.component_production_id = $1::bigint)
		  AND ($2::bigint IS NULL OR mu.menu_production_id = $2::bigint)
		  AND ($3::date IS NULL OR mu.production_date = $3::date)
		ORDER BY mu.usage_date DESC, mu.id DESC
	`
	rows, err := tx.Query(query, f.ComponentProductionID, f.MenuProductionID, f.ProductionDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.MaterialUsageDetail
	idxByID := make(map[int64]int)
	var idStrs []string

	for rows.Next() {
		var v model.MaterialUsageDetail
		if err := rows.Scan(&v.ID, &v.UsageDate, &v.ProductionDate, &v.Kind, &v.ItemName, &v.Unit, &v.Quantity, &v.TotalCost, &v.SourceLabel, &v.Note); err != nil {
			return nil, err
		}
		idxByID[v.ID] = len(out)
		idStrs = append(idStrs, strconv.FormatInt(v.ID, 10))
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}

	idsParam := strings.Join(idStrs, ",")
	if err := r.attachBatchAllocations(tx, idsParam, out, idxByID); err != nil {
		return nil, err
	}
	if err := r.attachComponentAllocations(tx, idsParam, out, idxByID); err != nil {
		return nil, err
	}
	return out, nil
}

func (r *StockRepository) attachBatchAllocations(tx *sql.Tx, idsParam string, out []model.MaterialUsageDetail, idxByID map[int64]int) error {
	query := `
		SELECT ba.material_usage_id,
		       ba.stock_batch_id,
		       sb.received_date,
		       COALESCE(sb.supplier, ''),
		       ba.qty_taken::text,
		       sb.unit_cost::text,
		       ba.cost::text
		FROM batch_allocations ba
		JOIN stock_batches sb ON sb.id = ba.stock_batch_id
		WHERE ba.material_usage_id = ANY(string_to_array($1::text, ',')::int[])
		ORDER BY sb.received_date ASC, ba.id ASC
	`
	rows, err := tx.Query(query, idsParam)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var usageID int64
		var a model.BatchAllocationDetail
		if err := rows.Scan(&usageID, &a.BatchID, &a.ReceivedDate, &a.Supplier, &a.QtyTaken, &a.UnitCost, &a.Cost); err != nil {
			return err
		}
		if idx, ok := idxByID[usageID]; ok {
			out[idx].BatchAllocations = append(out[idx].BatchAllocations, a)
		}
	}
	return rows.Err()
}

func (r *StockRepository) attachComponentAllocations(tx *sql.Tx, idsParam string, out []model.MaterialUsageDetail, idxByID map[int64]int) error {
	query := `
		SELECT ca.material_usage_id,
		       ca.component_production_id,
		       cp.production_date,
		       rec.name,
		       rec.yield_unit,
		       ca.qty_taken::text,
		       cp.unit_cost::text,
		       ca.cost::text
		FROM component_allocations ca
		JOIN component_productions cp ON cp.id = ca.component_production_id
		JOIN recipes rec ON rec.id = cp.recipe_id
		WHERE ca.material_usage_id = ANY(string_to_array($1::text, ',')::int[])
		ORDER BY cp.production_date ASC, ca.id ASC
	`
	rows, err := tx.Query(query, idsParam)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var usageID int64
		var a model.ComponentAllocationDetail
		if err := rows.Scan(&usageID, &a.ComponentProductionID, &a.ProductionDate, &a.ComponentName, &a.Unit, &a.QtyTaken, &a.UnitCost, &a.Cost); err != nil {
			return err
		}
		if idx, ok := idxByID[usageID]; ok {
			out[idx].ComponentAllocations = append(out[idx].ComponentAllocations, a)
		}
	}
	return rows.Err()
}
