package claude

import "strings"

var temperatureRejectingFamilies = []string{
	"claude-opus-4-7",
	"claude-opus-4-8",
}

func RejectsTemperature(model string) bool {
	if Claude56ModelID(model) != "" || IsOpus55(model) || IsFable52(model) || IsMythos52(model) {
		return true
	}
	id := normalizeEffortModelID(model)
	// Match exact 5.6 probe IDs, not arbitrary suffixes like "-preview".
	// The shared normalizer already strips -YYYYMMDD, but not @YYYYMMDD.
	name, date, dated := strings.Cut(id, "@")
	switch name {
	case "claude-opus-5-6", "claude-opus-5.6", "claude-sonnet-5-6", "claude-sonnet-5.6":
		return !dated || (len(date) == 8 && strings.Trim(date, "0123456789") == "")
	}
	for _, family := range temperatureRejectingFamilies {
		if id == family || strings.HasPrefix(id, family+"-") {
			return true
		}
	}
	return false
}
