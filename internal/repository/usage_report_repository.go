package repository

import (
	"database/sql"
	"golang-web/internal/model"
	"time"

	"github.com/sirupsen/logrus"
)

type UsageReportRepository struct {
	Log *logrus.Logger
}

func NewUsageReportRepository(logger *logrus.Logger) *UsageReportRepository {
	return &UsageReportRepository{
		Log: logger,
	}
}

func (r *UsageReportRepository) ListUsageDates(tx *sql.Tx, today time.Time) ([]model.UsageDateSummary, error) {
	query := `
		WITH d AS (
			SELECT production_date d FROM orders WHERE production_date <= $1::date
			UNION
			SELECT production_date FROM stock_movements WHERE type='USAGE' AND production_date <= $1::date
			UNION
			SELECT production_date FROM material_usages WHERE production_date <= $1::date
			UNION
			SELECT production_date FROM menu_productions WHERE production_date <= $1::date
			UNION
			SELECT production_date FROM component_productions WHERE production_date <= $1::date
		)
		SELECT d.d,
		       (SELECT COUNT(*) FROM orders o WHERE o.production_date=d.d),
		       (SELECT COALESCE(SUM(oi.portions),0) FROM orders o JOIN order_items oi ON oi.order_id=o.id WHERE o.production_date=d.d),
		       (
		         EXISTS(SELECT 1 FROM stock_movements m WHERE m.type='USAGE' AND m.production_date=d.d)
		         OR EXISTS(SELECT 1 FROM material_usages mu WHERE mu.production_date=d.d)
		       )
		FROM d
		ORDER BY d.d DESC
		LIMIT 30
	`
	rows, err := tx.Query(query, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.UsageDateSummary
	for rows.Next() {
		var x model.UsageDateSummary
		if err := rows.Scan(&x.Date, &x.OrderCount, &x.TotalPortions, &x.UsageRecorded); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *UsageReportRepository) ListPlanVsActual(tx *sql.Tx, date, today time.Time) ([]model.UsageInputRow, error) {
	query := `
		WITH RECURSIVE menu_totals AS (
			SELECT oi.menu_id recipe_id, SUM(oi.portions)::numeric qty
			FROM orders o
			JOIN order_items oi ON oi.order_id=o.id
			WHERE o.production_date=$1::date
			GROUP BY oi.menu_id
		), exploded AS (
			SELECT recipe_id, qty, 0 depth FROM menu_totals
			UNION ALL
			SELECT ri.sub_recipe_id, e.qty*ri.quantity/r.yield_qty, e.depth+1
			FROM exploded e
			JOIN recipes r ON r.id=e.recipe_id
			JOIN recipe_items ri ON ri.recipe_id=r.id AND ri.sub_recipe_id IS NOT NULL
			WHERE e.depth<20
		), planned AS (
			SELECT ri.ingredient_id, ROUND(SUM(e.qty*ri.quantity/r.yield_qty),4) planned_qty
			FROM exploded e
			JOIN recipes r ON r.id=e.recipe_id
			JOIN recipe_items ri ON ri.recipe_id=r.id AND ri.ingredient_id IS NOT NULL
			GROUP BY ri.ingredient_id
		), actual AS (
			SELECT ingredient_id, -SUM(quantity) actual_qty
			FROM stock_movements
			WHERE type='USAGE' AND production_date=$1::date
			GROUP BY ingredient_id
		), actual_cost AS (
			SELECT ingredient_id, SUM(total_cost) actual_cost
			FROM material_usages
			WHERE ingredient_id IS NOT NULL AND production_date=$1::date
			GROUP BY ingredient_id
		), latest_price AS (
			SELECT DISTINCT ON (ingredient_id) ingredient_id, price_per_purchase_unit
			FROM ingredient_prices
			WHERE effective_from <= $2::date
			ORDER BY ingredient_id, effective_from DESC
		)
		SELECT i.id,
		       i.name,
		       i.base_unit,
		       i.base_qty_per_purchase_unit::text,
		       COALESCE(p.planned_qty,0)::text,
		       COALESCE(a.actual_qty,0)::text,
		       (a.ingredient_id IS NOT NULL),
		       lp.price_per_purchase_unit::text,
		       ac.actual_cost::text
		FROM planned p
		FULL OUTER JOIN actual a ON a.ingredient_id=p.ingredient_id
		JOIN ingredients i ON i.id=COALESCE(p.ingredient_id,a.ingredient_id)
		LEFT JOIN latest_price lp ON lp.ingredient_id=i.id
		LEFT JOIN actual_cost ac ON ac.ingredient_id=i.id
		ORDER BY i.name
	`
	rows, err := tx.Query(query, date, today)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.UsageInputRow
	for rows.Next() {
		var x model.UsageInputRow
		var p sql.NullString
		var ac sql.NullString
		if err := rows.Scan(&x.IngredientID, &x.IngredientName, &x.BaseUnit, &x.BaseQtyPerPurchaseUnit, &x.PlannedQty, &x.ActualQty, &x.HasActual, &p, &ac); err != nil {
			return nil, err
		}
		if p.Valid {
			v := p.String
			x.PricePerPurchaseUnit = &v
		}
		if ac.Valid {
			v := ac.String
			x.ActualCost = &v
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

func (r *UsageReportRepository) ListComponentUsagesByDate(tx *sql.Tx, date time.Time) ([]model.ComponentUsageReportRow, error) {
	query := `
		SELECT rec.id,
		       rec.name,
		       rec.yield_unit,
		       SUM(mu.quantity)::text,
		       SUM(mu.total_cost)::text
		FROM material_usages mu
		JOIN recipes rec ON rec.id = mu.component_recipe_id
		WHERE mu.component_recipe_id IS NOT NULL
		  AND mu.production_date = $1::date
		GROUP BY rec.id, rec.name, rec.yield_unit
		ORDER BY rec.name
	`
	rows, err := tx.Query(query, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ComponentUsageReportRow
	for rows.Next() {
		var v model.ComponentUsageReportRow
		if err := rows.Scan(&v.ComponentRecipeID, &v.ComponentName, &v.Unit, &v.ActualQty, &v.ActualCost); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *UsageReportRepository) ListComponentProductionsByDate(tx *sql.Tx, date time.Time) ([]model.ComponentProductionSummary, error) {
	query := `
		SELECT cp.id,
		       cp.recipe_id,
		       rec.name,
		       rec.type,
		       rec.yield_unit,
		       cp.production_date,
		       cp.target_qty::text,
		       cp.actual_qty::text,
		       cp.remaining_qty::text,
		       cp.total_cost::text,
		       cp.unit_cost::text,
		       COALESCE(cp.note, '')
		FROM component_productions cp
		JOIN recipes rec ON rec.id = cp.recipe_id
		WHERE cp.production_date = $1::date
		ORDER BY cp.id DESC
	`
	rows, err := tx.Query(query, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.ComponentProductionSummary
	for rows.Next() {
		var v model.ComponentProductionSummary
		if err := rows.Scan(&v.ID, &v.RecipeID, &v.RecipeName, &v.RecipeType, &v.YieldUnit, &v.ProductionDate, &v.TargetQty, &v.ActualQty, &v.RemainingQty, &v.TotalCost, &v.UnitCost, &v.Note); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *UsageReportRepository) ListMenuProductionsByDate(tx *sql.Tx, date, today time.Time) ([]model.MenuProductionSummary, error) {
	query := menuEstimatedCogsCTE + `
		SELECT mp.id,
		       mp.menu_id,
		       rec.name,
		       mp.production_date,
		       mp.target_portions,
		       mp.actual_portions,
		       mp.total_cost::text,
		       mp.hpp_per_portion::text,
		       me.est_hpp::text,
		       CASE WHEN me.est_hpp IS NOT NULL THEN (mp.hpp_per_portion - me.est_hpp)::text ELSE NULL END,
		       COALESCE(mp.note, '')
		FROM menu_productions mp
		JOIN recipes rec ON rec.id = mp.menu_id
		LEFT JOIN menu_est me ON me.menu_id = mp.menu_id
		WHERE mp.production_date = $2::date
		ORDER BY mp.id DESC
	`
	rows, err := tx.Query(query, today, date)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.MenuProductionSummary
	for rows.Next() {
		var v model.MenuProductionSummary
		var est, variance sql.NullString
		if err := rows.Scan(&v.ID, &v.MenuID, &v.MenuName, &v.ProductionDate, &v.TargetPortions, &v.ActualPortions, &v.TotalCost, &v.ActualHppPerPortion, &est, &variance, &v.Note); err != nil {
			return nil, err
		}
		if est.Valid {
			val := est.String
			v.EstimatedHpp = &val
		}
		if variance.Valid {
			val := variance.String
			v.VariancePerPortion = &val
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *UsageReportRepository) GetPeriodSummary(tx *sql.Tx, from, to string) (model.PeriodUsageSummary, error) {
	var out model.PeriodUsageSummary
	out.From = from
	out.To = to

	query := `
		SELECT COUNT(DISTINCT ingredient_id) FILTER (WHERE ingredient_id IS NOT NULL),
		       COUNT(*),
		       COALESCE(SUM(total_cost) FILTER (WHERE ingredient_id IS NOT NULL), 0)::text,
		       COALESCE(SUM(total_cost) FILTER (WHERE component_recipe_id IS NOT NULL), 0)::text,
		       (SELECT COUNT(*) FROM menu_productions WHERE ($1::text='' OR production_date >= NULLIF($1::text,'')::date) AND ($2::text='' OR production_date <= NULLIF($2::text,'')::date)),
		       (SELECT COUNT(*) FROM component_productions WHERE ($1::text='' OR production_date >= NULLIF($1::text,'')::date) AND ($2::text='' OR production_date <= NULLIF($2::text,'')::date))
		FROM material_usages
		WHERE ($1::text = '' OR production_date >= NULLIF($1::text, '')::date)
		  AND ($2::text = '' OR production_date <= NULLIF($2::text, '')::date)
	`
	err := tx.QueryRow(query, from, to).Scan(
		&out.IngredientCount,
		&out.UsageTransactionQty,
		&out.TotalIngredientCost,
		&out.TotalComponentCost,
		&out.MenuProductionCount,
		&out.CompProductionCount,
	)
	return out, err
}
