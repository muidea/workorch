package content

import "strings"

func AllowedRuntimeRawContentFile(collection string, fileName string) bool {
	collection = strings.TrimSpace(collection)
	switch strings.TrimSpace(fileName) {
	case "dod-assessment.json", "summary-detail.json":
		return collection == "results"
	case "stdout.bin", "stderr.bin":
		return collection == "validation-output"
	default:
		return false
	}
}

func RuntimeRawContentType(fileName string) string {
	switch strings.TrimSpace(fileName) {
	case "dod-assessment.json", "summary-detail.json":
		return "application/json; charset=utf-8"
	default:
		return "application/octet-stream"
	}
}
