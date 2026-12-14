package utils

import (
	"errors"
	"log"
	"os"

	"github.com/spf13/viper"
)

const RegistrationEnabledKey = "auth.registration_enabled"

const RegistrationDefaultRoleKey = "auth.registration_default_role"

var ErrInvalidRegistrationRole = errors.New("invalid public registration role")

func RegistrationDefaultRole() (string, error) {
	if !viper.IsSet(RegistrationDefaultRoleKey) {
		return "guest", nil
	}
	role, ok := viper.Get(RegistrationDefaultRoleKey).(string)
	if ok {
		switch role {
		case "guest", "user", "vip_user":
			return role, nil
		}
	}
	return "", ErrInvalidRegistrationRole
}

func normalizeRegistrationConfig(source *viper.Viper) {
	auth := source.GetStringMap("auth")
	// AllSettings drops nulls and empty maps, which would preserve an earlier opt-in.
	if value, present := auth["registration_enabled"]; present {
		if _, ok := value.(bool); !ok {
			source.Set(RegistrationEnabledKey, false)
		}
	}
	value, present := auth["registration_default_role"]
	if present {
		if _, ok := value.(string); !ok {
			// Preserve explicit nulls through AllSettings and prevent map/scalar
			// merge rules from retaining an earlier role or blocking a correction.
			source.Set(RegistrationDefaultRoleKey, "")
		}
	}
}

func RegistrationEnabled() bool {
	// Only a boolean opt-in may open public signup, not a truthy string or number.
	enabled, _ := viper.Get(RegistrationEnabledKey).(bool)
	return enabled
}

func LoadConfigInFile(filename string) error {

	// When a file is specified, read from it; otherwise load by the default rule.
	// Default rule: current-directory/{env}.{ext}; ext supports json, yaml, etc.
	if filename == "" {
		env := GetEnvironment()
		log.Printf("Current environment: %s", env)
		if _, err := os.Stat("config"); os.IsNotExist(err) {
			log.Fatal("config directory does not exist")
		}

		// 1. read the "app" config file
		if FilesExists([]string{"config/app.yml", "config/app.yaml", "config/app.json"}) {
			v := viper.New()
			v.AddConfigPath("config")
			v.SetConfigName("app")
			if err := v.ReadInConfig(); err != nil {
				return err
			}

			normalizeRegistrationConfig(v)
			err := viper.MergeConfigMap(v.AllSettings())
			if err != nil {
				return err
			}
		}

		// 2. read the "env" config file, overriding values from app
		if FilesExists([]string{"config/" + env + ".yml", "config/" + env + ".yaml", "config/" + env + ".json"}) {
			v := viper.New()
			v.AddConfigPath("config")
			v.SetConfigName(env)
			if err := v.ReadInConfig(); err != nil {
				return err
			}

			normalizeRegistrationConfig(v)
			err := viper.MergeConfigMap(v.AllSettings())
			if err != nil {
				return err
			}
		}

		// 3. read the "custom" config, overriding the environment defaults
		if FilesExists([]string{"config/custom.yml", "config/custom.yaml", "config/custom.json"}) {
			v := viper.New()
			v.AddConfigPath("config")
			v.SetConfigName("custom")
			if err := v.ReadInConfig(); err != nil {
				return err
			}

			normalizeRegistrationConfig(v)
			err := viper.MergeConfigMap(v.AllSettings())
			if err != nil {
				return err
			}
		}

	} else {
		viper.SetConfigFile(filename)
		if err := viper.ReadInConfig(); err != nil {
			return err
		}
		normalizeRegistrationConfig(viper.GetViper())
	}

	// Override jwt.secret_key from PHYTOMNI_JWT_SECRET only when the env var is
	// non-empty. Empty or unset env leaves the file value in place — same
	// contract as PHYTOMNI_DB_DSN / PHYTOMNI_REDIS_PASSWORD. (viper.BindEnv would
	// treat a set-empty env as an override and wipe the file secret.)
	applyEnvJWTSecret()

	return nil
}

func applyEnvJWTSecret() {
	if v := os.Getenv("PHYTOMNI_JWT_SECRET"); v != "" {
		viper.Set("jwt.secret_key", v)
	}
}
