package repository

import (
	"database/sql"
	"golang-web/internal/model"
	"time"

	"github.com/sirupsen/logrus"
)

type MenuProductionRepository struct {
	Log *logrus.Logger
}

func NewMenuProductionRepository(logger *logrus.Logger) *MenuProductionRepository {
	return &MenuProductionRepository{Log: logger}
}

func (r *MenuProductionRepository) ListMenuOptions(tx *sql.Tx) ([]model.MenuOption, error) {
	rows, err := tx.Query(`SELECT id, name FROM recipes WHERE type = 'MENU' ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []model.MenuOption
	for rows.Next() {
		var v model.MenuOption
		if err := rows.Scan(&v.ID, &v.Name); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (r *MenuProductionRepository) FindMenuRecipe(tx *sql.Tx, id int64) (*model.ComponentRecipeOption, error) {
	v := new(model.ComponentRecipeOption)
	err := tx.QueryRow(
		`SELECT id, name, type, yield_qty::text, yield_unit, '0'
		 FROM recipes
		 WHERE id = $1 AND type = 'MENU'`,
		id,
	).Scan(&v.ID, &v.Name, &v.Type, &v.YieldQty, &v.YieldUnit, &v.StockQty)
	return v, err
}

func (r *MenuProductionRepository) InsertMenuProduction(tx *sql.Tx, prodDate time.Time, menuID int64, targetPortions, actualPortions int, note string) (int64, error) {
	var id int64
	err := tx.QueryRow(
		`INSERT INTO menu_productions (production_date, menu_id, target_portions, actual_portions, note)
		 VALUES ($1::date, $2, $3, $4, NULLIF($5::text, ''))
		 RETURNING id`,
		prodDate, menuID, targetPortions, actualPortions, note,
	).Scan(&id)
	return id, err
}

func (r *MenuProductionRepository) UpdateMenuProductionCost(tx *sql.Tx, id int64, totalCost, hppPerPortion string) error {
	_, err := tx.Exec(
		`UPDATE menu_productions SET total_cost = $2::numeric, hpp_per_portion = $3::numeric WHERE id = $1`,
		id, totalCost, hppPerPortion,
	)
	return err
}

const menuEstimatedCogsCTE = `
	WITH RECURSIVE exploded AS (
		SELECT r.id AS menu_id, r.id AS recipe_id, 1::numeric AS qty, 0 AS depth
		FROM recipes r
		WHERE r.type = 'MENU'
		UNION ALL
		SELECT e.menu_id, ri.sub_recipe_id, e.qty * ri.quantity / r.yield_qty, e.depth + 1
		FROM exploded e
		JOIN recipes r ON r.id = e.recipe_id
		JOIN recipe_items ri ON ri.recipe_id = r.id AND ri.sub_recipe_id IS NOT NULL
		WHERE e.depth < 20
	), menu_ingredients AS (
		SELECT e.menu_id, ri.ingredient_id, SUM(e.qty * ri.quantity / r.yield_qty) AS qty_per_portion
		FROM exploded e
		JOIN recipes r ON r.id = e.recipe_id
		JOIN recipe_items ri ON ri.recipe_id = r.id AND ri.ingredient_id IS NOT NULL
		GROUP BY e.menu_id, ri.ingredient_id
	), latest_price AS (
		SELECT DISTINCT ON (ingredient_id) ingredient_id, price_per_purchase_unit
		FROM ingredient_prices
		WHERE effective_from <= $1::date
		ORDER BY ingredient_id, effective_from DESC
	), menu_est AS (
		SELECT mi.menu_id,
		       CASE
		         WHEN COUNT(*) > 0 AND COUNT(*) = COUNT(lp.price_per_purchase_unit)
		         THEN ROUND(SUM(mi.qty_per_portion * lp.price_per_purchase_unit / i.base_qty_per_purchase_unit), 2)
		         ELSE NULL
		       END AS est_hpp
		FROM menu_ingredients mi
		JOIN ingredients i ON i.id = mi.ingredient_id
		LEFT JOIN latest_price lp ON lp.ingredient_id = mi.ingredient_id
		GROUP BY mi.menu_id
	)
`

func (r *MenuProductionRepository) ListMenuProductions(tx *sql.Tx, asOf time.Time) ([]model.MenuProductionSummary, error) {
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
		ORDER BY mp.production_date DESC, mp.id DESC
		LIMIT 100
	`
	rows, err := tx.Query(query, asOf)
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

func (r *MenuProductionRepository) FindMenuProduction(tx *sql.Tx, id int64, asOf time.Time) (*model.MenuProductionSummary, error) {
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
		WHERE mp.id = $2
	`
	v := new(model.MenuProductionSummary)
	var est, variance sql.NullString
	err := tx.QueryRow(query, asOf, id).Scan(&v.ID, &v.MenuID, &v.MenuName, &v.ProductionDate, &v.TargetPortions, &v.ActualPortions, &v.TotalCost, &v.ActualHppPerPortion, &est, &variance, &v.Note)
	if err != nil {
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
	return v, nil
}
