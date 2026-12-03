package config

type overrideConfigsHandler struct {
}

// NewOverrideConfigsHandler creates a new instance of type overrideConfigsHandler
func NewOverrideConfigsHandler() *overrideConfigsHandler {
	return &overrideConfigsHandler{}
}

// ReadAll will read the configs from all provided files and merge all read data
func (handler *overrideConfigsHandler) ReadAll(filenames ...string) (OverrideConfigs, error) {
	merged, _, err := handler.ReadAllWithIdentities(filenames...)
	return merged, err
}

// ReadAllWithIdentities merges the same ordered inputs as ReadAll and returns
// the identity of each input from its actual decode. On failure no partial
// merge or identity list is returned.
func (handler *overrideConfigsHandler) ReadAllWithIdentities(filenames ...string) (OverrideConfigs, []TOMLFileIdentity, error) {
	mergedConfigs := OverrideConfigs{}
	identities := make([]TOMLFileIdentity, 0, len(filenames))
	for _, filename := range filenames {
		readConfigs := OverrideConfigs{}
		identity, err := LoadTOMLWithIdentity(&readConfigs, filename)
		if err != nil {
			return OverrideConfigs{}, nil, err
		}

		mergedConfigs.OverridableConfigTomlValues = append(mergedConfigs.OverridableConfigTomlValues, readConfigs.OverridableConfigTomlValues...)
		identities = append(identities, identity)
	}

	return mergedConfigs, identities, nil
}
