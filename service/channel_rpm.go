package service

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

//go:embed channel_rpm.lua
var channelRPMScript string

var channelRPMLimiter = redis.NewScript(channelRPMScript)

type channelRPMWindow struct {
	mu        sync.Mutex
	requests  map[int][]time.Time
	nextSweep time.Time
	now       func() time.Time
}

var memoryChannelRPM = channelRPMWindow{requests: make(map[int][]time.Time)}

func (w *channelRPMWindow) allow(channelID, limit int, consume bool) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := time.Now()
	if w.now != nil {
		now = w.now()
	}
	cutoff := now.Add(-time.Minute)
	if !now.Before(w.nextSweep) {
		for id, requests := range w.requests {
			if len(requests) == 0 || !requests[len(requests)-1].After(cutoff) {
				delete(w.requests, id)
			}
		}
		w.nextSweep = now.Add(time.Minute)
	}
	requests := w.requests[channelID]
	first := 0
	for first < len(requests) && !requests[first].After(cutoff) {
		first++
	}
	if first > 0 {
		requests = requests[:copy(requests, requests[first:])]
	}
	allowed := len(requests) < limit
	if allowed && consume {
		requests = append(requests, now)
	}
	if len(requests) == 0 {
		delete(w.requests, channelID)
	} else {
		w.requests[channelID] = requests
	}
	return allowed
}

var memoryWorkspaceRPM = channelRPMWindow{requests: make(map[int][]time.Time)}

func AcquireWorkspaceRequest(c *gin.Context, m *model.WorkspaceMember) (func(), bool) {
	allowed, release := acquireConcurrencySlot(fmt.Sprintf("workspace_concurrency:%d", m.Id), m.Concurrency)
	if !allowed || m.Concurrency > 0 && release == nil {
		return nil, false
	}
	ok, err := checkRollingRPM(c.Request.Context(), &memoryWorkspaceRPM, "workspace_rpm", m.Id, m.RPM, true)
	if err != nil || !ok {
		if release != nil {
			release()
		}
		return nil, false
	}
	return release, true
}

func checkChannelRPM(ctx context.Context, channelID, limit int, consume bool) (bool, error) {
	return checkRollingRPM(ctx, &memoryChannelRPM, "channel_rpm", channelID, limit, consume)
}

func checkRollingRPM(ctx context.Context, window *channelRPMWindow, namespace string, channelID, limit int, consume bool) (bool, error) {
	if limit <= 0 {
		return true, nil
	}
	if !common.RedisEnabled {
		return window.allow(channelID, limit, consume), nil
	}
	// The Redis clock keeps the sliding window consistent across gateway nodes.
	// Redis failures must not fall back to an independent local counter.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	member := ""
	if consume {
		member = common.GetUUID()
	}
	allowed, err := channelRPMLimiter.Run(ctx, common.RDB, []string{fmt.Sprintf("%s:%d", namespace, channelID)}, limit, member).Int()
	return allowed == 1, err
}

func IsChannelRPMAvailable(channelID, limit int) bool {
	allowed, err := checkChannelRPM(context.Background(), channelID, limit, false)
	// Let the actual acquire report a storage failure as 503, not a false 429.
	return err != nil || allowed
}

// AcquireChannelRPM accounts for one relay attempt. It is never refunded on
// upstream failure or request completion; retries each consume their channel's
// budget. Selection and concurrency rejection do not consume this budget.
func AcquireChannelRPM(c *gin.Context, channelID, limit int) *types.NewAPIError {
	allowed, err := checkChannelRPM(c.Request.Context(), channelID, limit, true)
	if err != nil {
		logger.LogError(c, common.LogText("channel RPM limiter unavailable (channel #%d): %v", channelID, err))
		return types.NewErrorWithStatusCode(errors.New(i18n.T(c, i18n.MsgChannelRPMUnavailable)), "channel_rpm_unavailable", http.StatusServiceUnavailable, types.ErrOptionWithSkipRetry())
	}
	if !allowed {
		return ChannelRPMLimitError(c)
	}
	return nil
}

func ChannelRPMLimitError(c *gin.Context) *types.NewAPIError {
	return types.NewErrorWithStatusCode(errors.New(i18n.T(c, i18n.MsgChannelRPMLimit)), "channel_rpm_limit_exceeded", http.StatusTooManyRequests, types.ErrOptionWithSkipRetry())
}

// channelRPMSelectionError preserves the same public error on HTTP and sockets.
func channelRPMSelectionError() *ChannelSelectError {
	return &ChannelSelectError{StatusCode: http.StatusTooManyRequests, Code: "channel_rpm_limit_exceeded", MessageID: i18n.MsgChannelRPMLimit}
}
