package configcore

func boolPtr(value bool) *bool {
	return &value
}

func isEnabled(value *bool) bool {
	return value != nil && *value
}

func cloneBoolPtr(source *bool) *bool {
	if source == nil {
		return nil
	}
	value := *source
	return &value
}
