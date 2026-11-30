CREATE TABLE stock_batches (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  stock_movement_id INT UNIQUE REFERENCES stock_movements (id) ON DELETE CASCADE,
  ingredient_id INT NOT NULL REFERENCES ingredients (id),
  received_date DATE NOT NULL,
  supplier TEXT,
  initial_qty NUMERIC NOT NULL CHECK (initial_qty > 0),
  remaining_qty NUMERIC NOT NULL CHECK (remaining_qty >= 0 AND remaining_qty <= initial_qty),
  total_cost NUMERIC NOT NULL CHECK (total_cost >= 0),
  unit_cost NUMERIC NOT NULL CHECK (unit_cost >= 0),
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_stock_batches_fifo
  ON stock_batches (ingredient_id, received_date ASC, id ASC)
  WHERE remaining_qty > 0;

CREATE TABLE component_productions (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  recipe_id INT NOT NULL REFERENCES recipes (id),
  production_date DATE NOT NULL,
  target_qty NUMERIC NOT NULL CHECK (target_qty > 0),
  actual_qty NUMERIC NOT NULL CHECK (actual_qty > 0),
  remaining_qty NUMERIC NOT NULL CHECK (remaining_qty >= 0 AND remaining_qty <= actual_qty),
  total_cost NUMERIC NOT NULL DEFAULT 0 CHECK (total_cost >= 0),
  unit_cost NUMERIC NOT NULL DEFAULT 0 CHECK (unit_cost >= 0),
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_component_productions_fifo
  ON component_productions (recipe_id, production_date ASC, id ASC)
  WHERE remaining_qty > 0;

CREATE TABLE menu_productions (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  production_date DATE NOT NULL,
  menu_id INT NOT NULL REFERENCES recipes (id),
  target_portions INT NOT NULL CHECK (target_portions > 0),
  actual_portions INT NOT NULL CHECK (actual_portions > 0),
  total_cost NUMERIC NOT NULL DEFAULT 0 CHECK (total_cost >= 0),
  hpp_per_portion NUMERIC NOT NULL DEFAULT 0 CHECK (hpp_per_portion >= 0),
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX idx_menu_productions_date
  ON menu_productions (production_date DESC, menu_id);

CREATE TABLE material_usages (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  usage_date DATE NOT NULL,
  production_date DATE NOT NULL,
  ingredient_id INT REFERENCES ingredients (id),
  component_recipe_id INT REFERENCES recipes (id),
  component_production_id INT REFERENCES component_productions (id) ON DELETE CASCADE,
  menu_production_id INT REFERENCES menu_productions (id) ON DELETE CASCADE,
  stock_movement_id INT UNIQUE REFERENCES stock_movements (id) ON DELETE CASCADE,
  quantity NUMERIC NOT NULL CHECK (quantity > 0),
  total_cost NUMERIC NOT NULL DEFAULT 0 CHECK (total_cost >= 0),
  note TEXT,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK ((ingredient_id IS NULL) <> (component_recipe_id IS NULL)),
  CHECK (NOT (component_production_id IS NOT NULL AND menu_production_id IS NOT NULL))
);

CREATE INDEX idx_material_usages_prod_date ON material_usages (production_date);
CREATE INDEX idx_material_usages_comp_prod ON material_usages (component_production_id);
CREATE INDEX idx_material_usages_menu_prod ON material_usages (menu_production_id);

CREATE TABLE batch_allocations (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  material_usage_id INT NOT NULL REFERENCES material_usages (id) ON DELETE CASCADE,
  stock_batch_id INT NOT NULL REFERENCES stock_batches (id),
  qty_taken NUMERIC NOT NULL CHECK (qty_taken > 0),
  cost NUMERIC NOT NULL CHECK (cost >= 0)
);

CREATE INDEX idx_batch_allocations_usage ON batch_allocations (material_usage_id);
CREATE INDEX idx_batch_allocations_batch ON batch_allocations (stock_batch_id);

CREATE TABLE component_allocations (
  id INT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  material_usage_id INT NOT NULL REFERENCES material_usages (id) ON DELETE CASCADE,
  component_production_id INT NOT NULL REFERENCES component_productions (id),
  qty_taken NUMERIC NOT NULL CHECK (qty_taken > 0),
  cost NUMERIC NOT NULL CHECK (cost >= 0)
);

CREATE INDEX idx_component_allocations_usage ON component_allocations (material_usage_id);
CREATE INDEX idx_component_allocations_prod ON component_allocations (component_production_id);

-- Backfill existing stock_movements (if any) into stock_batches and material_usages in FIFO order.
DO $$
DECLARE
  mov RECORD;
  bat RECORD;
  needed NUMERIC;
  take NUMERIC;
  slice_cost NUMERIC;
  usage_id INT;
  usage_cost NUMERIC;
  unit_price NUMERIC;
  tot_cost NUMERIC;
BEGIN
  FOR mov IN
    SELECT id, ingredient_id, movement_date, type, quantity, total_cost, production_date, note
    FROM stock_movements
    ORDER BY movement_date ASC, id ASC
  LOOP
    IF mov.quantity > 0 THEN
      tot_cost := COALESCE(mov.total_cost, 0);
      unit_price := CASE WHEN mov.quantity > 0 THEN ROUND(tot_cost / mov.quantity, 6) ELSE 0 END;
      INSERT INTO stock_batches (
        stock_movement_id, ingredient_id, received_date, supplier,
        initial_qty, remaining_qty, total_cost, unit_cost, note
      ) VALUES (
        mov.id, mov.ingredient_id, mov.movement_date, NULL,
        mov.quantity, mov.quantity, tot_cost, unit_price, mov.note
      );
    ELSIF mov.quantity < 0 THEN
      needed := ABS(mov.quantity);
      usage_cost := 0;
      usage_id := NULL;

      IF mov.type = 'USAGE' THEN
        INSERT INTO material_usages (
          usage_date, production_date, ingredient_id, stock_movement_id, quantity, total_cost, note
        ) VALUES (
          mov.movement_date, COALESCE(mov.production_date, mov.movement_date), mov.ingredient_id,
          mov.id, needed, 0, mov.note
        ) RETURNING id INTO usage_id;
      END IF;

      FOR bat IN
        SELECT id, initial_qty, remaining_qty, total_cost
        FROM stock_batches
        WHERE ingredient_id = mov.ingredient_id AND remaining_qty > 0
        ORDER BY received_date ASC, id ASC
      LOOP
        EXIT WHEN needed <= 0;
        take := LEAST(needed, bat.remaining_qty);
        slice_cost := ROUND((take / bat.initial_qty) * bat.total_cost, 2);

        UPDATE stock_batches
        SET remaining_qty = remaining_qty - take
        WHERE id = bat.id;

        IF usage_id IS NOT NULL THEN
          INSERT INTO batch_allocations (material_usage_id, stock_batch_id, qty_taken, cost)
          VALUES (usage_id, bat.id, take, slice_cost);
          usage_cost := usage_cost + slice_cost;
        END IF;

        needed := needed - take;
      END LOOP;

      IF usage_id IS NOT NULL THEN
        UPDATE material_usages SET total_cost = usage_cost WHERE id = usage_id;
      END IF;
    END IF;
  END LOOP;
END $$;
