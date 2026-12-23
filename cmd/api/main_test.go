package main

import (
 "net/http/httptest"
 "os"
 "testing"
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
