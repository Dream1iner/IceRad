package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
)

// config is stored in ~/Library/Application Support/IceRadio/config.json.
type config struct {
	Station int `json:"station"`
	Volume  int `json:"volume"`
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "IceRadio", "config.json"), nil
}

func loadConfig(path string) config {
	c := config{Volume: 60}
	if data, err := os.ReadFile(path); err == nil {
		if json.Unmarshal(data, &c) != nil {
			c = config{Volume: 60}
		}
	}
	if c.Station < 0 || c.Station >= len(stations) {
		c.Station = 0
	}
	c.Volume = max(0, min(100, c.Volume))
	return c
}

func (c config) save(path string) {
	data, _ := json.Marshal(c)
	err := os.MkdirAll(filepath.Dir(path), 0o755)
	if err == nil {
		err = os.WriteFile(path, data, 0o644)
	}
	if err != nil {
		log.Print("settings not saved: ", err)
	}
}
