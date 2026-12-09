package deviceshare

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"

	"gopkg.in/yaml.v3"
)

const (
	DefaultMinutes    = 15
	ConfigKey         = "user.device_share_policy"
	DefaultConfigJSON = `{"invite_ttl_minutes":15}`
)

type Minutes int

func (m *Minutes) UnmarshalYAML(node *yaml.Node) error {
	if node.Tag != "!!int" {
		return errors.New("邀请有效期须为整数分钟")
	}
	return node.Decode((*int)(m))
}

type Policy struct {
	InviteTTLMinutes Minutes `json:"invite_ttl_minutes" yaml:"invite_ttl_minutes"`
}

func (p Policy) Validate() error {
	if p.InviteTTLMinutes < 1 || p.InviteTTLMinutes > 1440 {
		return errors.New("邀请有效期须为 1 到 1440 之间的整数分钟")
	}
	return nil
}

func ParsePolicy(raw []byte) (Policy, error) {
	var p Policy
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&p); err != nil {
		return p, errors.New("邀请有效期须为整数分钟，且配置不能包含未知字段")
	}
	var trailing any
	if decoder.Decode(&trailing) != io.EOF {
		return p, errors.New("邀请有效期配置格式无效")
	}
	return p, p.Validate()
}
