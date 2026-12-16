package traintracks_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	traintracks "github.com/EliWorkedOnThat/TrainTracks"
)

// Limit each client IP to 2 requests per minute on an HTTP server.
func Example() {
	config := traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 2}
	if err := config.Validate(); err != nil { // check once, so NewLimiter can't fail
		fmt.Println(err)
		return
	}

	pc, err := traintracks.NewPerClient(traintracks.PerClientConfig{
		IdleTimeout: time.Hour,
		NewLimiter: func() traintracks.Limiter {
			fw, _ := traintracks.NewFixedWindow(config)
			return fw
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	limit, err := traintracks.Middleware(traintracks.MiddlewareConfig{
		Limiter: pc,
		Key:     traintracks.ByIP,
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	hello := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "hello")
	})
	handler := limit(hello) // in a real server: http.ListenAndServe(":8080", handler)

	for range 3 {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		fmt.Println(w.Code)
	}
	// Output:
	// 200
	// 200
	// 429
}

func ExampleNewFixedWindow() {
	fw, err := traintracks.NewFixedWindow(traintracks.FixedWindowConfig{
		Timeframe: time.Minute,
		Capacity:  3,
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	for range 4 {
		fmt.Println(fw.Allow())
	}
	// Output:
	// true
	// true
	// true
	// false
}

func ExampleNewFixedWindow_invalid() {
	_, err := traintracks.NewFixedWindow(traintracks.FixedWindowConfig{
		Timeframe: 0,
		Capacity:  -1,
	})
	fmt.Println(err != nil)
	// Output: true
}

func ExampleNewTokenBucket() {
	tb, err := traintracks.NewTokenBucket(traintracks.TokenBucketConfig{
		Capacity:          2, // burst of 2
		RefillRate:        1, // then 1 per second
		InitialTokenCount: 2, // start full
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	for range 3 {
		fmt.Println(tb.Allow())
	}
	// Output:
	// true
	// true
	// false
}

func ExampleFixedWindowPreset() {
	config := traintracks.FixedWindowPreset(traintracks.Strict)
	fmt.Println(config.Capacity, "per", config.Timeframe)

	config.Capacity = 20 // a preset is a plain config, so you can tweak it
	fw, err := traintracks.NewFixedWindow(config)
	if err != nil {
		fmt.Println(err)
		return
	}
	fmt.Println(fw.Allow())
	// Output:
	// 10 per 1m0s
	// true
}

func ExampleNewPerClient() {
	config := traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 1}
	if err := config.Validate(); err != nil {
		fmt.Println(err)
		return
	}

	pc, err := traintracks.NewPerClient(traintracks.PerClientConfig{
		IdleTimeout: time.Hour,
		MaxClients:  100_000,
		NewLimiter: func() traintracks.Limiter {
			fw, _ := traintracks.NewFixedWindow(config)
			return fw
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(pc.Allow("alice"))
	fmt.Println(pc.Allow("alice")) // alice used her 1 request
	fmt.Println(pc.Allow("bob"))   // bob has his own limit
	// Output:
	// true
	// false
	// true
}

func ExampleByHeader() {
	key := traintracks.ByHeader("X-API-Key")

	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-API-Key", "abc123")
	k, ok := key(r)
	fmt.Printf("%q %v\n", k, ok)

	k, ok = key(httptest.NewRequest("GET", "/", nil)) // no header: no key
	fmt.Printf("%q %v\n", k, ok)
	// Output:
	// "6ca13d52ca70c883e0f0" true
	// "" false
}

// Send your own response when a client is over the limit.
func ExampleMiddleware_onLimited() {
	config := traintracks.FixedWindowConfig{Timeframe: time.Minute, Capacity: 1}
	if err := config.Validate(); err != nil {
		fmt.Println(err)
		return
	}

	pc, err := traintracks.NewPerClient(traintracks.PerClientConfig{
		IdleTimeout: time.Hour,
		NewLimiter: func() traintracks.Limiter {
			fw, _ := traintracks.NewFixedWindow(config)
			return fw
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	limit, err := traintracks.Middleware(traintracks.MiddlewareConfig{
		Limiter: pc,
		Key:     traintracks.ByIP,
		OnLimited: func(w http.ResponseWriter, r *http.Request, wait time.Duration) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests) // custom handlers set the status themselves
			fmt.Fprint(w, `{"error":"slow down"}`)
		},
	})
	if err != nil {
		fmt.Println(err)
		return
	}

	handler := limit(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "ok")
	}))

	for range 2 {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		fmt.Println(w.Code, w.Body.String())
	}
	// Output:
	// 200 ok
	// 429 {"error":"slow down"}
}
