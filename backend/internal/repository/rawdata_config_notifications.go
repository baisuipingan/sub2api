package repository

import (
	"context"
	"strconv"

	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/redis/go-redis/v9"
)

const rawdataReloadChannel = "sub2api:gateway_rawdata:config"

type rawdataConfigNotifications struct {
	redis *redis.Client
}

func NewRawdataConfigNotifications(client *redis.Client) service.RawdataConfigNotifications {
	if client == nil {
		return nil
	}
	return &rawdataConfigNotifications{redis: client}
}

func (n *rawdataConfigNotifications) Publish(ctx context.Context, version int64) error {
	return n.redis.Publish(ctx, rawdataReloadChannel, strconv.FormatInt(version, 10)).Err()
}

func (n *rawdataConfigNotifications) Subscribe(ctx context.Context) <-chan int64 {
	versions := make(chan int64, 1)
	subscription := n.redis.Subscribe(ctx, rawdataReloadChannel)
	messages := subscription.Channel()
	go func() {
		defer close(versions)
		defer func() { _ = subscription.Close() }()
		for {
			select {
			case <-ctx.Done():
				return
			case message, ok := <-messages:
				if !ok {
					return
				}
				version, err := strconv.ParseInt(message.Payload, 10, 64)
				if err != nil || version < 1 {
					continue
				}
				select {
				case versions <- version:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return versions
}
