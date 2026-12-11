package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

const VoipCancelConfigKey = "share.cancel"
const VoipCancelDefaultJSON = `{"enabled":false,"command_devices":[]}`

// A lab-verified pair is required before using the command channel. Versions
// tested for one model do not opt another model into the rollout.
type VoipCommandDevice struct {
	BoardModel      string `json:"board_model" yaml:"board_model"`
	FirmwareVersion string `json:"firmware_version" yaml:"firmware_version"`
}

type VoipCancelPolicy struct {
	Enabled        bool                `json:"enabled" yaml:"enabled"`
	CommandDevices []VoipCommandDevice `json:"command_devices" yaml:"command_devices"`
}

func ParseVoipCancelPolicy(raw json.RawMessage) (VoipCancelPolicy, error) {
	var value *VoipCancelPolicy
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil || value == nil {
		return VoipCancelPolicy{}, errors.New("共享通话撤销配置格式无效")
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		return VoipCancelPolicy{}, errors.New("共享通话撤销配置必须是单个对象")
	}
	return *value, value.Validate()
}

func (p VoipCancelPolicy) Validate() error {
	if len(p.CommandDevices) > 100 {
		return errors.New("最多配置 100 个已验证的板型和固件版本组合")
	}
	seen := make(map[VoipCommandDevice]bool, len(p.CommandDevices))
	for _, device := range p.CommandDevices {
		for _, value := range []string{device.BoardModel, device.FirmwareVersion} {
			if len(value) == 0 || len(value) > 128 || strings.TrimSpace(value) != value || strings.ContainsAny(value, "*?") {
				return errors.New("请填写精确的板型及固件版本，不使用通配符")
			}
		}
		if seen[device] {
			return errors.New("已验证的板型及固件版本不能重复")
		}
		seen[device] = true
	}
	return nil
}
