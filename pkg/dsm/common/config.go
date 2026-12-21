/*
 * Copyright 2021 Synology Inc.
 */

package common

import (
	log "github.com/sirupsen/logrus"
	"gopkg.in/yaml.v2"
	"io/ioutil"
)

type ClientInfo struct {
	Host string `yaml:"host"`
	// DataHosts are the addresses iSCSI and NVMe/TCP connect to. Host is where
	// the WebAPI is reached, and on some models that is a management port the
	// data should not travel over. Empty means the data goes to Host as well.
	DataHosts          []string `yaml:"dataHosts"`
	Port               int      `yaml:"port"`
	Https              bool     `yaml:"https"`
	Username           string   `yaml:"username"`
	Password           string   `yaml:"password"`
	TLSCACert          string   `yaml:"tlsCACert"`
	TLSServerName      string   `yaml:"tlsServerName"`
	InsecureSkipVerify bool     `yaml:"insecureSkipVerify"`
}

type SynoInfo struct {
	Clients []ClientInfo `yaml:"clients"`
}

func LoadConfig(configPath string) (*SynoInfo, error) {
	file, err := ioutil.ReadFile(configPath)
	if err != nil {
		log.Errorf("Unable to open config file: %v", err)
		return nil, err
	}

	info := SynoInfo{}
	err = yaml.Unmarshal(file, &info)
	if err != nil {
		log.Errorf("Failed to parse config: %v", err)
		return nil, err
	}

	return &info, nil
}
