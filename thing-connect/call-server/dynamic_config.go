package main

import (
	"encoding/json"
	"errors"

	callhandler "thing-connect/call-server/handler"
	"thing-connect/internal/call"
	"thing-connect/internal/config"
	"thing-connect/internal/dynamicconfig"
)

func callDynamicConfig(client *dynamicconfig.Client, fallbackTiRTC config.TirtcCfg, server *callhandler.Server) (*dynamicconfig.Client, []dynamicconfig.Ref, error) {
	if client == nil {
		return nil, nil, errors.New("dynamic config client is unavailable")
	}
	refs := []dynamicconfig.Ref{
		{Namespace: "call-server", Key: "call.contact_policy", Apply: func(snapshot dynamicconfig.Snapshot) error {
			var value struct {
				Max int `json:"max_contacts_per_device"`
			}
			if err := json.Unmarshal(snapshot.Value, &value); err != nil {
				return err
			}
			current := server.Config()
			current.Service.MaxContactsPerDevice = value.Max
			server.UpdateConfig(current)
			return nil
		}},
		callRoomRef(server.Config().Service, server.UpdateRoomPolicy),
		{Namespace: "common", Key: "tirtc", Reload: "restart", Apply: func(snapshot dynamicconfig.Snapshot) error {
			resolved, err := dynamicconfig.ResolveTiRTC(snapshot, fallbackTiRTC)
			if err != nil {
				return err
			}
			current := server.Config()
			current.Tirtc = resolved
			server.UpdateConfig(current)
			return nil
		}},
	}
	return client, refs, nil
}

func callRoomRef(fallback config.ServiceCfg, apply func(call.RoomPolicy) error) dynamicconfig.Ref {
	return dynamicconfig.Ref{Namespace: "call-server", Key: "call.room_policy", Apply: func(snapshot dynamicconfig.Snapshot) error {
		var policy call.RoomPolicy
		var err error
		if snapshot.Revision == 0 {
			policy, err = fallback.CallPolicy()
		} else {
			policy, err = call.ParseRoomPolicy(snapshot.Value)
		}
		if err != nil {
			return err
		}
		return apply(policy)
	}}
}
