package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChannelRPMRollingWindow(t *testing.T) {
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			previousRedis, previousRDB := common.RedisEnabled, common.RDB
			server := miniredis.RunT(t)
			client := redis.NewClient(&redis.Options{Addr: server.Addr()})
			common.RedisEnabled, common.RDB = backend == "redis", client
			t.Cleanup(func() {
				common.RedisEnabled, common.RDB = previousRedis, previousRDB
				require.NoError(t, client.Close())
			})
			window := channelRPMWindow{requests: make(map[int][]time.Time)}
			start := time.Unix(1800000059, 0)
			for _, step := range []struct {
				seconds, channel, limit int
				consume, allowed        bool
			}{
				{0, 1, 2, false, true}, {0, 1, 2, false, true},
				{0, 1, 2, true, true}, {2, 1, 2, true, true},
				{2, 1, 2, true, false}, {2, 1, 2, false, false},
				{2, 2, 1, true, true},   // another channel has its own budget
				{59, 1, 2, true, false}, // crossing a calendar minute does not reset it
				{60, 1, 2, true, true}, {60, 1, 2, true, false},
				{62, 1, 2, true, true},
				{62, 1, 1, true, false}, // lowering a limit keeps previous attempts
				{62, 1, 3, true, true},  // raising it takes effect immediately
				{123, 1, 1, true, true},
			} {
				now := start.Add(time.Duration(step.seconds) * time.Second)
				var allowed bool
				if backend == "memory" {
					window.now = func() time.Time { return now }
					allowed = window.allow(step.channel, step.limit, step.consume)
				} else {
					server.SetTime(now)
					var err error
					allowed, err = checkChannelRPM(context.Background(), step.channel, step.limit, step.consume)
					require.NoError(t, err)
				}
				assert.Equal(t, step.allowed, allowed, "step=%+v", step)
			}
		})
	}
}

func TestChannelRPMConcurrentAcquisition(t *testing.T) {
	for _, backend := range []string{"memory", "redis", "real-redis"} {
		t.Run(backend, func(t *testing.T) {
			address := os.Getenv("TEST_CHANNEL_REDIS_ADDR")
			if backend == "real-redis" && address == "" {
				t.Skip("TEST_CHANNEL_REDIS_ADDR is not configured")
			}
			previousRedis, previousRDB := common.RedisEnabled, common.RDB
			if backend != "real-redis" {
				address = miniredis.RunT(t).Addr()
			}
			client := redis.NewClient(&redis.Options{Addr: address})
			common.RedisEnabled, common.RDB = backend != "memory", client
			const channelID = 983617
			t.Cleanup(func() {
				if backend != "memory" {
					require.NoError(t, client.Del(context.Background(), "channel_rpm:983617").Err())
				}
				memoryChannelRPM.mu.Lock()
				delete(memoryChannelRPM.requests, channelID)
				memoryChannelRPM.mu.Unlock()
				common.RedisEnabled, common.RDB = previousRedis, previousRDB
				require.NoError(t, client.Close())
			})
			start := make(chan struct{})
			results := make(chan bool, 2)
			var workers sync.WaitGroup
			for range 2 {
				workers.Go(func() {
					<-start
					allowed, err := checkChannelRPM(context.Background(), channelID, 1, true)
					assert.NoError(t, err)
					results <- allowed
				})
			}
			close(start)
			workers.Wait()
			first, second := <-results, <-results
			assert.NotEqual(t, first, second, "exactly one request must consume the last slot")
			assert.False(t, IsChannelRPMAvailable(channelID, 1))
			allowed, err := checkChannelRPM(context.Background(), channelID, 0, true)
			require.NoError(t, err)
			assert.True(t, allowed, "zero disables the limit")
		})
	}
}

func TestChannelRPMRedisFailureDoesNotBypassLimit(t *testing.T) {
	require.NoError(t, i18n.Init())
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	previousRedis, previousRDB := common.RedisEnabled, common.RDB
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() { common.RedisEnabled, common.RDB = previousRedis, previousRDB })
	require.NoError(t, client.Close())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	apiErr := AcquireChannelRPM(c, 1, 10)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusServiceUnavailable, apiErr.StatusCode)
	assert.Nil(t, AcquireChannelRPM(c, 1, 0), "unlimited channels do not depend on Redis")
}
