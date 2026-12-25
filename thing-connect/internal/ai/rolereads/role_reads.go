// Package rolereads bounds cloud role lookups across dashboard and detail requests.
package rolereads

import (
	"context"
	"sync"
	"time"

	"thing-connect/internal/tirtcapi"
)

type RoleReader interface {
	GetRole(context.Context, string) (*tirtcapi.Role, error)
}

// All interactive reads, including single-device and default details, share
// slots across runtime replacements. Never queue behind a full cloud timeout.
var roleSlots = make(chan struct{}, 8)

func Read(ctx context.Context, cloud RoleReader, id string) (*tirtcapi.Role, error) {
	wait, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	select {
	case roleSlots <- struct{}{}:
		defer func() { <-roleSlots }()
	case <-wait.Done():
		return nil, wait.Err()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	call, stop := context.WithTimeout(ctx, 10*time.Second)
	defer stop()
	role, err := cloud.GetRole(call, id)
	if call.Err() != nil {
		return nil, call.Err()
	}
	return role, err
}

// Store results by input position. Each worker owns its slot until the
// upstream call actually returns, including on cancellation.
func batch(ctx context.Context, cloud RoleReader, ids []string) []*tirtcapi.Role {
	results := make([]*tirtcapi.Role, len(ids))
	jobs := make(chan int)
	var workers sync.WaitGroup
	for i := 0; i < min(4, len(ids)); i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			for j := range jobs {
				if ctx.Err() != nil {
					return
				}
				if role, err := Read(ctx, cloud, ids[j]); err == nil {
					results[j] = role
				}
			}
		}()
	}
send:
	for i := range ids {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	workers.Wait()
	return results
}

func List(ctx context.Context, cloud RoleReader, ids []string, fallback string) []*tirtcapi.Role {
	ctx, cancel := context.WithTimeout(ctx, 21*time.Second)
	defer cancel()
	custom := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != fallback {
			custom = append(custom, id)
		}
	}
	items := make([]*tirtcapi.Role, 0, len(custom))
	for _, role := range batch(ctx, cloud, custom) {
		if role != nil {
			items = append(items, role)
		}
	}
	return items
}

// Names reserves time for the final access check before the client deadline.
func Names(ctx context.Context, cloud RoleReader, ids []string) map[string]string {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	names := map[string]string{}
	for i, role := range batch(ctx, cloud, ids) {
		if role != nil && (role.ID == "" || role.ID == ids[i]) {
			names[ids[i]] = role.Name
		}
	}
	return names
}
