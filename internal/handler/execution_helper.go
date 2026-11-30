package handler

import (
	"golang-web/internal/model"
	"golang-web/internal/view"
	"strconv"
	"strings"
)

type ExtraUsageLine struct {
	Item     string
	Quantity string
}

func mergePlannedAndExtraLines(
	planned []model.ProductionPlannedItem,
	submittedItems, submittedQtys []string,
) ([]model.ProductionPlannedItem, []ExtraUsageLine) {
	if len(submittedItems) == 0 {
		return planned, nil
	}

	submittedByKey := make(map[string]string, len(submittedItems))
	usedKeys := make(map[string]bool, len(planned))

	for i := range submittedItems {
		key := strings.TrimSpace(submittedItems[i])
		if key == "" {
			continue
		}
		qty := ""
		if i < len(submittedQtys) {
			qty = strings.TrimSpace(submittedQtys[i])
		}
		if _, exists := submittedByKey[key]; !exists {
			submittedByKey[key] = qty
		}
	}

	out := make([]model.ProductionPlannedItem, len(planned))
	copy(out, planned)
	for i := range out {
		key := out[i].Kind + ":" + strconv.FormatInt(out[i].TargetID, 10)
		if q, ok := submittedByKey[key]; ok {
			out[i].ActualQty = q
			usedKeys[key] = true
		}
	}

	var extra []ExtraUsageLine
	for i := range submittedItems {
		key := strings.TrimSpace(submittedItems[i])
		qty := ""
		if i < len(submittedQtys) {
			qty = strings.TrimSpace(submittedQtys[i])
		}
		if key == "" && qty == "" {
			continue
		}
		if key != "" && usedKeys[key] {
			usedKeys[key] = false // only consume first match for planned rows
			continue
		}
		extra = append(extra, ExtraUsageLine{Item: key, Quantity: qty})
	}
	return out, extra
}

func padExtraLines(extra []ExtraUsageLine, minRows int) []ExtraUsageLine {
	for len(extra) < minRows {
		extra = append(extra, ExtraUsageLine{})
	}
	return extra
}

func toComponentOptions(opts []model.ComponentRecipeOption) []view.ComponentOptionRow {
	return view.ComponentOptionRows(opts)
}
