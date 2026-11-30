package repository

import (
	"database/sql"
	"golang-web/internal/model"
	"time"

	"github.com/sirupsen/logrus"
)

type ComponentRepository struct {
	Log *logrus.Logger
}

func NewComponentRepository(logger *logrus.Logger) *ComponentRepository {
	return &ComponentRepository{Log: logger}
}

func (r *ComponentRepository) ListComponentRecipes(tx *sql.Tx) ([]model.ComponentRecipeOption, error) {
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

func (r *ComponentRepository) FindComponentRecipe(tx *sql.Tx, id int64) (*model.ComponentRecipeOption, error) {
	query := `
		SELECT rec.id,
		       rec.name,
		       rec.type,
		       rec.yield_qty::text,
		       rec.yield_unit,
		       COALESCE(SUM(cp.remaining_qty), 0)::text AS stock_qty
		FROM recipes rec
		LEFT JOIN component_productions cp ON cp.recipe_id = rec.id
		WHERE rec.id = $1 AND rec.type IN ('COMPONENT', 'PREPARED')
		GROUP BY rec.id, rec.name, rec.type, rec.yield_qty, rec.yield_unit
	`
	v := new(model.ComponentRecipeOption)
	err := tx.QueryRow(query, id).Scan(&v.ID, &v.Name, &v.Type, &v.YieldQty, &v.YieldUnit, &v.StockQty)
	return v, err
}

func (r *ComponentRepository) LockComponentRecipe(tx *sql.Tx, id int64) (*model.ComponentRecipeOption, error) {
	v := new(model.ComponentRecipeOption)
	err := tx.QueryRow(
		`SELECT id, name, type, yield_qty::text, yield_unit
		 FROM recipes
		 WHERE id = $1 AND type IN ('COMPONENT', 'PREPARED')
		 FOR UPDATE`,
		id,
	).Scan(&v.ID, &v.Name, &v.Type, &v.YieldQty, &v.YieldUnit)
	return v, err
}

func (r *ComponentRepository) ListDirectRecipeItems(tx *sql.Tx, recipeID int64) ([]model.RecipeDirectItem, error) {
	query := `
		WITH ing_stock AS (
			SELECT ingredient_id, COALESCE(SUM(remaining_qty), 0) AS qty
			FROM stock_batches
			GROUP BY ingredient_id
		), comp_stock AS (
			SELECT recipe_id, COALESCE(SUM(remaining_qty), 0) AS qty
			FROM component_productions
			GROUP BY recipe_id
		)
		SELECT CASE WHEN ri.sub_recipe_id IS NOT NULL THEN 'component' ELSE 'ingredient' END AS kind,
		       COALESCE(ri.sub_recipe_id, ri.ingredient_id) AS target_id,
		       COALESCE(sr.name, i.name) AS name,
		       COALESCE(sr.yield_unit, i.base_unit) AS unit,
		       ri.quantity::text,
		       CASE
		         WHEN ri.sub_recipe_id IS NOT NULL THEN COALESCE(cs.qty, 0)
		         ELSE COALESCE(ist.qty, 0)
		       END::text AS available_stock
		FROM recipe_items ri
		LEFT JOIN ingredients i ON i.id = ri.ingredient_id
		LEFT JOIN recipes sr ON sr.id = ri.sub_recipe_id
		LEFT JOIN ing_stock ist ON ist.ingredient_id = ri.ingredient_id
		LEFT JOIN comp_stock cs ON cs.recipe_id = ri.sub_recipe_id
		WHERE ri.recipe_id = $1
		ORDER BY ri.id
	`
	rows, err := tx.Query(query, recipeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.RecipeDirectItem
	for rows.Next() {
		var v model.RecipeDirectItem
		if err := rows.Scan(&v.Kind, &v.TargetID, &v.Name, &v.Unit, &v.QtyPerYield, &v.AvailableStock); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *ComponentRepository) LockComponentBatches(tx *sql.Tx, recipeID int64) ([]model.StockBatchRecord, error) {
	query := `
		SELECT id, production_date, actual_qty::text, remaining_qty::text, unit_cost::text, total_cost::text
		FROM component_productions
		WHERE recipe_id = $1 AND remaining_qty > 0
		ORDER BY production_date ASC, id ASC
		FOR UPDATE
	`
	rows, err := tx.Query(query, recipeID)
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

func (r *ComponentRepository) DeductComponentBatch(tx *sql.Tx, compProdID int64, newRemaining string) error {
	_, err := tx.Exec(`UPDATE component_productions SET remaining_qty = $2::numeric WHERE id = $1`, compProdID, newRemaining)
	return err
}

func (r *ComponentRepository) InsertComponentAllocation(tx *sql.Tx, usageID, compProdID int64, qtyTaken, cost string) error {
	_, err := tx.Exec(
		`INSERT INTO component_allocations (material_usage_id, component_production_id, qty_taken, cost)
		 VALUES ($1, $2, $3::numeric, $4::numeric)`,
		usageID, compProdID, qtyTaken, cost,
	)
	return err
}

func (r *ComponentRepository) InsertComponentProduction(tx *sql.Tx, recipeID int64, prodDate time.Time, targetQty, actualQty, note string) (int64, error) {
	var id int64
	err := tx.QueryRow(
		`INSERT INTO component_productions (recipe_id, production_date, target_qty, actual_qty, remaining_qty, note)
		 VALUES ($1, $2::date, $3::numeric, $4::numeric, $4::numeric, NULLIF($5::text, ''))
		 RETURNING id`,
		recipeID, prodDate, targetQty, actualQty, note,
	).Scan(&id)
	return id, err
}

func (r *ComponentRepository) UpdateComponentProductionCost(tx *sql.Tx, id int64, totalCost, unitCost string) error {
	_, err := tx.Exec(
		`UPDATE component_productions SET total_cost = $2::numeric, unit_cost = $3::numeric WHERE id = $1`,
		id, totalCost, unitCost,
	)
	return err
}

func (r *ComponentRepository) ListComponentProductions(tx *sql.Tx) ([]model.ComponentProductionSummary, error) {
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
		ORDER BY cp.production_date DESC, cp.id DESC
		LIMIT 100
	`
	rows, err := tx.Query(query)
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

func (r *ComponentRepository) FindComponentProduction(tx *sql.Tx, id int64) (*model.ComponentProductionSummary, error) {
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
		WHERE cp.id = $1
	`
	v := new(model.ComponentProductionSummary)
	err := tx.QueryRow(query, id).Scan(&v.ID, &v.RecipeID, &v.RecipeName, &v.RecipeType, &v.YieldUnit, &v.ProductionDate, &v.TargetQty, &v.ActualQty, &v.RemainingQty, &v.TotalCost, &v.UnitCost, &v.Note)
	return v, err
}
