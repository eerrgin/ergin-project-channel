package main

import (
 "net/http/httptest"
 "os"
 "testing"
 "time"
)

func TestLoadConfigUsesSafeConcurrencyDefault(t *testing.T) {
 old,ok:=os.LookupEnv("MAX_CONCURRENT_REQUESTS")
 _=os.Unsetenv("MAX_CONCURRENT_REQUESTS")
 defer func(){ if ok { _=os.Setenv("MAX_CONCURRENT_REQUESTS",old) } else { _=os.Unsetenv("MAX_CONCURRENT_REQUESTS") } }()
 if got:=loadConfig().maxConcurrent; got!=2048 { t.Fatalf("maxConcurrent=%d, want 2048",got) }
}

func TestLoadConfigRejectsInvalidConcurrency(t *testing.T) {
 t.Setenv("MAX_CONCURRENT_REQUESTS","-5")
 if got:=loadConfig().maxConcurrent; got!=2048 { t.Fatalf("maxConcurrent=%d, want fallback 2048",got) }
}

func TestWriteJSONSetsContentTypeAndStatus(t *testing.T) {
 rec:=httptest.NewRecorder()
 writeJSON(rec,202,map[string]string{"status":"accepted"})
 if rec.Code!=202 { t.Fatalf("status=%d, want 202",rec.Code) }
 if got:=rec.Header().Get("Content-Type"); got!="application/json" { t.Fatalf("content type=%q",got) }
}

func TestCircuitBreakerOpensAndAllowsSingleHalfOpenProbe(t *testing.T) {
 breaker := newCircuitBreaker(2, 10*time.Millisecond)
 if !breaker.Allow() { t.Fatal("closed breaker should allow request") }
 breaker.Failure()
 if !breaker.Allow() { t.Fatal("breaker should remain closed below threshold") }
 breaker.Failure()
 if breaker.Allow() { t.Fatal("open breaker should reject requests") }
 time.Sleep(15*time.Millisecond)
 if !breaker.Allow() { t.Fatal("breaker should allow one half-open probe after timeout") }
 if breaker.Allow() { t.Fatal("breaker should reject concurrent half-open probes") }
 breaker.Success()
 if !breaker.Allow() { t.Fatal("successful probe should close breaker") }
}

func TestCircuitBreakerReopensWhenHalfOpenProbeFails(t *testing.T) {
 breaker := newCircuitBreaker(1, 10*time.Millisecond)
 breaker.Failure()
 time.Sleep(15*time.Millisecond)
 if !breaker.Allow() { t.Fatal("breaker should allow half-open probe") }
 breaker.Failure()
 if breaker.Allow() { t.Fatal("failed half-open probe should reopen breaker") }
}
