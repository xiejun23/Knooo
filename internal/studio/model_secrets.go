package studio

import (
	"encoding/json"
	"errors"
	"maps"

	"github.com/xiejun23/Knooo/internal/distill"
)

func modelKeyBinding(profile modelConnection, config distill.Config) []byte {
	binding, _ := json.Marshal([4]string{profile.ID, profile.Preset, config.Provider, config.BaseURL})
	return binding
}

// Existing single-endpoint secrets and per-endpoint usage IDs keep their original binding.
func modelSecretBinding(profile modelConnection, config distill.Config) []byte {
	if len(profile.OtherEndpoints) == 0 {
		return modelKeyBinding(profile, config)
	}
	binding, _ := json.Marshal([]any{profile.ID, profile.Preset, profile.endpoints(config)})
	return binding
}

// Only a previously saved protocol and address can use the stored key for a draft test.
func (a *app) reusableKey(id string, preset string, current distill.Config) string {
	previous, found := a.loadSavedModelConnection(id)
	if !found || previous.Preset != preset {
		return ""
	}
	config, err := previous.validatedConfig("")
	if err != nil || previous.endpoints(config)[endpointProtocol(current)] != current.BaseURL {
		return ""
	}
	return a.savedModelKey(previous, config)
}

// A default switch keeps the ciphertext. Removing an endpoint narrows the key's binding.
func (a *app) keyForEndpointEdit(previous, current modelConnection, config distill.Config) (key string, keep bool, err error) {
	oldConfig, err := previous.validatedConfig("")
	if err != nil {
		return "", false, nil
	}
	oldEndpoints := previous.endpoints(oldConfig)
	newEndpoints := current.endpoints(config)
	if maps.Equal(oldEndpoints, newEndpoints) {
		return "", true, nil
	}
	key = a.savedModelKey(previous, oldConfig)
	for protocol, address := range newEndpoints {
		if oldEndpoints[protocol] == address {
			continue
		}
		if key != "" && len(newEndpoints) > 1 {
			return "", false, errors.New("新增或更改了端点，请重新填写密钥以授权这些地址，或选择清除已存密钥")
		}
		return "", false, nil
	}
	return key, false, nil
}

func (a *app) savedModelKey(profile modelConnection, config distill.Config) string {
	if a.data == "" {
		return a.keys.values[profile.ID]
	}
	var secret []byte
	if a.db.QueryRow(`SELECT secret FROM model_keys WHERE id=?`, profile.ID).Scan(&secret) != nil {
		return ""
	}
	return a.unlockModelKey(profile, config, secret)
}

func (a *app) unlockModelKey(profile modelConnection, config distill.Config, secret []byte) string {
	if len(secret) == 0 {
		return ""
	}
	key, err := protectModelKey(a.data, secret, modelSecretBinding(profile, config), true)
	if err != nil {
		return ""
	}
	return string(key)
}

func (a *app) writeModelConnection(profile modelConnection, secret []byte, remove, keepKey bool) error {
	tx, err := a.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if remove {
		_, err = tx.Exec(`DELETE FROM settings WHERE name=?`, "model:"+profile.ID)
	} else {
		content, _ := json.Marshal(profile)
		_, err = tx.Exec(`INSERT INTO settings VALUES(?,?) ON CONFLICT(name) DO UPDATE SET content=excluded.content`, "model:"+profile.ID, string(content))
	}
	if err != nil {
		return err
	}
	if keepKey {
		return tx.Commit()
	}
	if len(secret) == 0 {
		_, err = tx.Exec(`DELETE FROM model_keys WHERE id=?`, profile.ID)
	} else {
		_, err = tx.Exec(`INSERT INTO model_keys VALUES(?,?) ON CONFLICT(id) DO UPDATE SET secret=excluded.secret`, profile.ID, secret)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
