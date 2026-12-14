package ttredis_test

import (
	"context"
	"fmt"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
	"github.com/EliWorkedOnThat/TrainTracks/ttredis"
	"github.com/redis/go-redis/v9"
)

// No Output comment: this needs a real Redis, so go test only compiles it.
func ExampleNewFixedWindow() {
	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
	defer client.Close()

	limiter, err := ttredis.NewFixedWindow(client, "api", traintracks.FixedWindowConfig{
		Timeframe: time.Minute,
		Capacity:  60,
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	d, err := limiter.Decide(context.Background(), "user_42")
	if err != nil {
		fmt.Println("redis error:", err)
		return
	}
	fmt.Println(d.Allowed, d.RetryAfter)
}
