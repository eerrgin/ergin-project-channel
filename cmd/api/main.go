package main

import (
 "context"
 "crypto/sha256"
 "crypto/subtle"
 "encoding/hex"
 "encoding/json"
 "errors"
 "fmt"
 "log"
 "net/http"
 "os"
 "os/signal"
 "strconv"
 "strings"
 "sync"
 "sync/atomic"
 "syscall"
 "time"

 "github.com/jackc/pgx/v5"
 "github.com/jackc/pgx/v5/pgxpool"
 "github.com/prometheus/client_golang/prometheus"
 "github.com/prometheus/client_golang/prometheus/promhttp"
 "github.com/redis/go-redis/v9"
 "golang.org/x/time/rate"
 "go.opentelemetry.io/otel"
 "go.opentelemetry.io/otel/attribute"
 "go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
 "go.opentelemetry.io/otel/propagation"
 sdktrace "go.opentelemetry.io/otel/sdk/trace"
 "go.opentelemetry.io/otel/sdk/resource"
 "go.opentelemetry.io/otel/semconv/v1.26.0"
 "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
 amqp "github.com/rabbitmq/amqp091-go"
)

type config struct { addr, databaseURL, readDatabaseURL, redisURL, amqpURL, queue, apiToken string; maxConcurrent int }
type application struct {
 cfg config
 db *pgxpool.Pool
 readDB *pgxpool.Pool
 cache *redis.Client
 broker *amqp.Connection
 limiter chan struct{}
 rateLimiter *rate.Limiter
 inFlight atomic.Int64
 inFlightGauge prometheus.Gauge
 requests *prometheus.CounterVec
 latency *prometheus.HistogramVec
 cacheBreaker *circuitBreaker
}
type jobRequest struct { Type string `json:"type"`; Payload json.RawMessage `json:"payload"` }
type apiError struct { Error string `json:"error"` }

const statsCacheKey = "stats:jobs:count"
const statsCacheTTL = 15 * time.Second
const cacheOperationTimeout = 150 * time.Millisecond

type circuitBreaker struct {
 mu sync.Mutex
 threshold int
 resetTimeout time.Duration
 failures int
 openedAt time.Time
 probeInFlight bool
}

func newCircuitBreaker(threshold int, resetTimeout time.Duration) *circuitBreaker {
 if threshold < 1 { threshold = 1 }
 if resetTimeout <= 0 { resetTimeout = time.Second }
 return &circuitBreaker{threshold: threshold, resetTimeout: resetTimeout}
}

func (b *circuitBreaker) Allow() bool {
 b.mu.Lock()
 defer b.mu.Unlock()
 if b.openedAt.IsZero() { return true }
 if time.Since(b.openedAt) < b.resetTimeout || b.probeInFlight { return false }
 b.probeInFlight = true
 return true
}

func (b *circuitBreaker) Success() {
 b.mu.Lock()
 b.failures = 0
 b.openedAt = time.Time{}
 b.probeInFlight = false
 b.mu.Unlock()
}

func (b *circuitBreaker) Failure() {
 b.mu.Lock()
 defer b.mu.Unlock()
 b.probeInFlight = false
 b.failures++
 if b.failures >= b.threshold { b.openedAt = time.Now() }
}

func env(key, fallback string) string { if v:=os.Getenv(key); v!="" { return v }; return fallback }
func loadConfig() config {
 n,err:=strconv.Atoi(env("MAX_CONCURRENT_REQUESTS","2048")); if err!=nil || n<1 { n=2048 }
 return config{addr:env("HTTP_ADDR",":8080"),databaseURL:env("DATABASE_URL","postgres://app:app@localhost:5432/app?sslmode=disable"),readDatabaseURL:os.Getenv("READ_DATABASE_URL"),redisURL:env("REDIS_URL","redis://localhost:6379/0"),amqpURL:env("AMQP_URL","amqp://app:app@localhost:5672/"),queue:env("QUEUE_NAME","jobs-v2"),apiToken:os.Getenv("API_TOKEN"),maxConcurrent:n}
}
func newApplication(c config) (*application,error) {
 if strings.EqualFold(env("APP_ENV","development"),"production") && len(c.apiToken)<32 { return nil,fmt.Errorf("API_TOKEN must contain at least 32 characters in production") }
 ctx,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel()
 db,err:=pgxpool.New(ctx,c.databaseURL); if err!=nil { return nil,fmt.Errorf("postgres config: %w",err) }
 if err=db.Ping(ctx); err!=nil { db.Close(); return nil,fmt.Errorf("postgres ping: %w",err) }
 readDB:=db
 if c.readDatabaseURL!="" {
  replica,replicaErr:=pgxpool.New(ctx,c.readDatabaseURL)
  if replicaErr!=nil { log.Printf("read replica configuration unavailable; using primary for reads: %v",replicaErr) } else if replicaErr=replica.Ping(ctx); replicaErr!=nil { replica.Close(); log.Printf("read replica unavailable; using primary for reads: %v",replicaErr) } else { readDB=replica }
 }
 opt,err:=redis.ParseURL(c.redisURL); if err!=nil { if readDB!=db { readDB.Close() }; db.Close(); return nil,err }
 cache:=redis.NewClient(opt); cacheCtx,cancelCache:=context.WithTimeout(ctx,time.Second); if err=cache.Ping(cacheCtx).Err(); err!=nil { log.Printf("redis cache unavailable at startup; database fallback active: %v",err) }; cancelCache()
 broker,err:=amqp.Dial(c.amqpURL); if err!=nil { if readDB!=db { readDB.Close() }; db.Close(); cache.Close(); return nil,fmt.Errorf("rabbitmq dial: %w",err) }
 ch,err:=broker.Channel(); if err!=nil { broker.Close(); if readDB!=db { readDB.Close() }; db.Close(); cache.Close(); return nil,err }
 _,err=ch.QueueDeclare(c.queue,true,false,false,false,amqp.Table{"x-queue-type":"quorum","x-dead-letter-exchange":"","x-dead-letter-routing-key":c.queue+".dlq"})
 if err==nil { _,err=ch.QueueDeclare(c.queue+".dlq",true,false,false,false,amqp.Table{"x-queue-type":"quorum"}) }
 if err==nil { _,err=ch.QueueDeclare(c.queue+".retry",true,false,false,false,amqp.Table{"x-queue-type":"quorum","x-message-ttl":int32(5000),"x-dead-letter-exchange":"","x-dead-letter-routing-key":c.queue}) }
 ch.Close()
 if err!=nil { broker.Close(); if readDB!=db { readDB.Close() }; db.Close(); cache.Close(); return nil,err }
 req:=prometheus.NewCounterVec(prometheus.CounterOpts{Name:"http_requests_total",Help:"Completed HTTP requests."},[]string{"method","route","status"})
 lat:=prometheus.NewHistogramVec(prometheus.HistogramOpts{Name:"http_request_duration_seconds",Help:"HTTP request latency."},[]string{"method","route"})
 inFlightGauge:=prometheus.NewGauge(prometheus.GaugeOpts{Name:"requests_in_flight",Help:"Requests currently being processed."})
 prometheus.MustRegister(req,lat,inFlightGauge)
 return &application{cfg:c,db:db,readDB:readDB,cache:cache,broker:broker,limiter:make(chan struct{},c.maxConcurrent),rateLimiter:rate.NewLimiter(1000,2000),requests:req,latency:lat,inFlightGauge:inFlightGauge,cacheBreaker:newCircuitBreaker(5,10*time.Second)},nil
}
func (a *application) close(){ _=a.broker.Close(); _=a.cache.Close(); if a.readDB!=a.db { a.readDB.Close() }; a.db.Close() }
func writeJSON(w http.ResponseWriter,status int,v any){ w.Header().Set("Content-Type","application/json"); w.WriteHeader(status); _=json.NewEncoder(w).Encode(v) }
func (a *application) routes() http.Handler {
 mux:=http.NewServeMux()
 mux.HandleFunc("GET /healthz",func(w http.ResponseWriter,r *http.Request){ writeJSON(w,200,map[string]string{"status":"alive"}) })
 mux.HandleFunc("GET /readyz",a.ready)
 mux.Handle("GET /metrics",promhttp.Handler())
 mux.HandleFunc("POST /v1/jobs",a.submitJob)
 mux.HandleFunc("GET /v1/stats",a.stats)
 return a.middleware(otelhttp.NewHandler(mux,"http.server"))
}
func (a *application) ready(w http.ResponseWriter,r *http.Request){
 ctx,cancel:=context.WithTimeout(r.Context(),1500*time.Millisecond); defer cancel()
 if err:=a.db.Ping(ctx); err!=nil { writeJSON(w,503,apiError{"database unavailable"}); return }
 if a.broker.IsClosed(){ writeJSON(w,503,apiError{"message broker unavailable"}); return }
 writeJSON(w,200,map[string]string{"status":"ready"})
}
func (a *application) submitJob(w http.ResponseWriter,r *http.Request){
 r.Body=http.MaxBytesReader(w,r.Body,1<<20)
 var in jobRequest
 dec:=json.NewDecoder(r.Body); dec.DisallowUnknownFields()
 if err:=dec.Decode(&in); err!=nil || strings.TrimSpace(in.Type)=="" || len(in.Payload)==0 || !json.Valid(in.Payload) { writeJSON(w,400,apiError{"provide a type and valid JSON payload"}); return }
 key:=strings.TrimSpace(r.Header.Get("Idempotency-Key"))
 if len(key)<8 || len(key)>128 { writeJSON(w,400,apiError{"Idempotency-Key header is required (8-128 characters)"}); return }
 ctx,cancel:=context.WithTimeout(r.Context(),2*time.Second); defer cancel()
 requestHash:=sha256.Sum256(append([]byte(in.Type+":"),in.Payload...))
 hashText:=hex.EncodeToString(requestHash[:])
 traceCarrier:=propagation.MapCarrier{}
 otel.GetTextMapPropagator().Inject(r.Context(),traceCarrier)
 body,err:=json.Marshal(map[string]any{"idempotency_key":key,"type":in.Type,"payload":in.Payload,"trace_context":map[string]string(traceCarrier)})
 if err!=nil { writeJSON(w,500,apiError{"could not encode job"}); return }
 tx,err:=a.db.Begin(ctx); if err!=nil { writeJSON(w,503,apiError{"job store temporarily unavailable"}); return }; defer tx.Rollback(ctx)
 var outboxID int64
 err=tx.QueryRow(ctx,"INSERT INTO outbox (idempotency_key,event_type,payload,request_hash) VALUES ($1,'job.created',$2,$3) ON CONFLICT (idempotency_key) DO NOTHING RETURNING id",key,body,hashText).Scan(&outboxID)
 if err!=nil && !errors.Is(err,pgx.ErrNoRows) { writeJSON(w,503,apiError{"could not persist job request"}); return }
 if errors.Is(err,pgx.ErrNoRows) { var existingHash string; if e:=tx.QueryRow(ctx,"SELECT request_hash FROM outbox WHERE idempotency_key=$1",key).Scan(&existingHash); e!=nil { writeJSON(w,503,apiError{"idempotency lookup failed"}); return }; if existingHash!=hashText { writeJSON(w,409,apiError{"Idempotency-Key was already used with a different request"}); return } }
 if err=tx.Commit(ctx); err!=nil { writeJSON(w,503,apiError{"could not commit job request"}); return }
 writeJSON(w,202,map[string]any{"status":"accepted","idempotency_key":key})
}

func (a *application) dispatchOutbox(ctx context.Context) {
 ticker:=time.NewTicker(250*time.Millisecond); defer ticker.Stop()
 for {
  select { case <-ctx.Done(): return; case <-ticker.C: }
  tx,err:=a.db.Begin(ctx); if err!=nil { log.Printf("outbox begin: %v",err); continue }
  var id int64; var payload []byte
  err=tx.QueryRow(ctx,"SELECT id,payload FROM outbox WHERE published_at IS NULL AND available_at<=now() ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED").Scan(&id,&payload)
  if errors.Is(err,pgx.ErrNoRows) { _=tx.Rollback(ctx); continue }
  if err!=nil { _=tx.Rollback(ctx); log.Printf("outbox select: %v",err); continue }
  var envelope struct { TraceContext map[string]string `json:"trace_context"` }
  _=json.Unmarshal(payload,&envelope)
  headers:=amqp.Table{}
  for k,v:=range envelope.TraceContext { headers[k]=v }
  publishCtx,publishSpan:=otel.Tracer("ergin-project-channel/outbox").Start(ctx,"outbox.publish")
  ch,err:=a.broker.Channel()
  if err==nil { err=ch.Confirm(false) }
  publishErr:=err
  if publishErr==nil {
   confirms:=ch.NotifyPublish(make(chan amqp.Confirmation,1))
   publishErr=ch.PublishWithContext(publishCtx,"",a.cfg.queue,false,false,amqp.Publishing{Headers:headers,ContentType:"application/json",DeliveryMode:amqp.Persistent,Timestamp:time.Now().UTC(),Body:payload})
   if publishErr==nil { select { case c:=<-confirms: if !c.Ack { publishErr=errors.New("broker rejected outbox event") }; case <-ctx.Done(): publishErr=ctx.Err(); case <-time.After(2*time.Second): publishErr=errors.New("publisher confirm timeout") } }
  }
  publishSpan.End()
  if ch!=nil { _=ch.Close() }
  var updateErr error
  if publishErr==nil {
   _,updateErr=tx.Exec(ctx,"UPDATE outbox SET published_at=now(),attempts=attempts+1 WHERE id=$1",id)
  } else {
   _,updateErr=tx.Exec(ctx,"UPDATE outbox SET attempts=attempts+1,available_at=now()+LEAST(interval '5 minutes', interval '1 second' * power(2,LEAST(attempts,8))) WHERE id=$1",id)
  }
  if updateErr!=nil { _=tx.Rollback(ctx); log.Printf("outbox state update: %v",updateErr); continue }
  if err=tx.Commit(ctx); err!=nil { log.Printf("outbox commit: %v",err); continue }
  if publishErr!=nil { log.Printf("outbox publish deferred: %v",publishErr) }
 }
}

func (a *application) cachedJobCount(ctx context.Context) (int64, bool) {
 if !a.cacheBreaker.Allow() { return 0, false }
 cacheCtx, cancel := context.WithTimeout(ctx, cacheOperationTimeout)
 defer cancel()
 count, err := a.cache.Get(cacheCtx, statsCacheKey).Int64()
 if err == nil { a.cacheBreaker.Success(); return count, true }
 if err == redis.Nil { a.cacheBreaker.Success(); return 0, false }
 a.cacheBreaker.Failure()
 return 0, false
}

func (a *application) cacheJobCount(ctx context.Context, count int64) {
 if !a.cacheBreaker.Allow() { return }
 cacheCtx, cancel := context.WithTimeout(ctx, cacheOperationTimeout)
 defer cancel()
 if err := a.cache.Set(cacheCtx, statsCacheKey, count, statsCacheTTL).Err(); err != nil {
  a.cacheBreaker.Failure()
  log.Printf("cache job count: %v", err)
  return
 }
 a.cacheBreaker.Success()
}

func (a *application) invalidateJobCountCache(ctx context.Context) {
 if !a.cacheBreaker.Allow() { return }
 cacheCtx, cancel := context.WithTimeout(ctx, cacheOperationTimeout)
 defer cancel()
 if err := a.cache.Del(cacheCtx, statsCacheKey).Err(); err != nil {
  a.cacheBreaker.Failure()
  log.Printf("invalidate job count cache: %v", err)
  return
 }
 a.cacheBreaker.Success()
}

func (a *application) stats(w http.ResponseWriter,r *http.Request){
 ctx,cancel:=context.WithTimeout(r.Context(),time.Second); defer cancel()
 if count, ok := a.cachedJobCount(ctx); ok {
  writeJSON(w,200,map[string]int64{"jobs_recorded":count,"requests_in_flight":a.inFlight.Load()})
  return
 }
 var count int64
 if err:=a.readDB.QueryRow(ctx,"SELECT count(*) FROM jobs").Scan(&count); err!=nil {
  if a.readDB!=a.db { log.Printf("read replica query failed; falling back to primary: %v",err); err=a.db.QueryRow(ctx,"SELECT count(*) FROM jobs").Scan(&count) }
  if err!=nil { writeJSON(w,503,apiError{"statistics unavailable"}); return }
 }
 a.cacheJobCount(ctx,count)
 writeJSON(w,200,map[string]int64{"jobs_recorded":count,"requests_in_flight":a.inFlight.Load()})
}
func (a *application) middleware(next http.Handler) http.Handler {
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  start:=time.Now()
  rw:=&statusWriter{ResponseWriter:w,status:200}
  route:="unmatched"
  switch r.URL.Path { case "/healthz": route="/healthz"; case "/readyz": route="/readyz"; case "/metrics": route="/metrics"; case "/v1/jobs": route="/v1/jobs"; case "/v1/stats": route="/v1/stats" }
  defer func(){
   a.requests.WithLabelValues(r.Method,route,strconv.Itoa(rw.status)).Inc()
   a.latency.WithLabelValues(r.Method,route).Observe(time.Since(start).Seconds())
  }()
  if strings.HasPrefix(r.URL.Path,"/v1/") && a.cfg.apiToken!="" {
   supplied:=strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"),"Bearer "))
   if subtle.ConstantTimeCompare([]byte(supplied),[]byte(a.cfg.apiToken))!=1 { http.Error(rw,"unauthorized",http.StatusUnauthorized); return }
  }
  if !a.rateLimiter.Allow() {
   rw.Header().Set("Retry-After","1")
   http.Error(rw,"rate limit exceeded",http.StatusTooManyRequests)
   return
  }
  select {
  case a.limiter<-struct{}{}:
   defer func(){<-a.limiter}()
  default:
   http.Error(rw,"server busy",http.StatusServiceUnavailable)
   return
  }
  a.inFlight.Add(1)
  a.inFlightGauge.Inc()
  defer func(){ a.inFlight.Add(-1); a.inFlightGauge.Dec() }()
  next.ServeHTTP(rw,r)
 })
}
type statusWriter struct{ http.ResponseWriter; status int }
func(w *statusWriter) WriteHeader(code int){ w.status=code; w.ResponseWriter.WriteHeader(code) }
func (a *application) worker(ctx context.Context){
 for ctx.Err()==nil {
  ch,err:=a.broker.Channel(); if err!=nil { log.Printf("worker channel: %v",err); time.Sleep(time.Second); continue }
  if err=ch.Confirm(false); err!=nil { _=ch.Close(); log.Printf("worker confirms: %v",err); time.Sleep(time.Second); continue }
  confirms:=ch.NotifyPublish(make(chan amqp.Confirmation,32))
  _=ch.Qos(32,0,false)
  deliveries,err:=ch.Consume(a.cfg.queue,"api-worker",false,false,false,false,nil)
  if err!=nil { _=ch.Close(); log.Printf("worker consume: %v",err); time.Sleep(time.Second); continue }
  for d:=range deliveries {
   var item struct { IdempotencyKey string `json:"idempotency_key"`; Type string `json:"type"`; Payload json.RawMessage `json:"payload"` }
   if json.Unmarshal(d.Body,&item)!=nil { _=d.Nack(false,false); continue }
   carrier:=propagation.MapCarrier{}
   for k,v:=range d.Headers { if value,ok:=v.(string); ok { carrier[k]=value } }
   jobCtx:=otel.GetTextMapPropagator().Extract(ctx,carrier)
   jobCtx,jobSpan:=otel.Tracer("ergin-project-channel/worker").Start(jobCtx,"job.process")
   tx,txErr:=a.db.Begin(jobCtx)
   if txErr==nil {
    var jobID int64
    txErr=tx.QueryRow(jobCtx,"INSERT INTO jobs (idempotency_key,job_type,payload,status) VALUES ($1,$2,$3,'processed') ON CONFLICT (idempotency_key) DO NOTHING RETURNING id",item.IdempotencyKey,item.Type,item.Payload).Scan(&jobID)
    if errors.Is(txErr,pgx.ErrNoRows) { _=tx.Rollback(jobCtx); jobSpan.End(); a.invalidateJobCountCache(ctx); _=d.Ack(false); continue }
    if txErr==nil { _,txErr=tx.Exec(jobCtx,"INSERT INTO job_events (job_id,job_type,payload) VALUES ($1,$2,$3)",jobID,item.Type,item.Payload) }
    if txErr==nil { txErr=tx.Commit(jobCtx) } else { _=tx.Rollback(jobCtx) }
   }
   jobSpan.End()
   err=txErr
   if err!=nil {
    log.Printf("persist job: %v",err)
    retryCount:=int32(0)
    if raw,ok:=d.Headers["x-retry-count"]; ok { switch n:=raw.(type) { case int32: retryCount=n; case int64: retryCount=int32(n) } }
    if retryCount>=5 { _=d.Nack(false,false); continue }
    headers:=amqp.Table{}
    for k,v:=range d.Headers { headers[k]=v }
    headers["x-retry-count"]=retryCount+1
    pubErr:=ch.PublishWithContext(ctx,"",a.cfg.queue+".retry",false,false,amqp.Publishing{Headers:headers,ContentType:d.ContentType,DeliveryMode:amqp.Persistent,Timestamp:time.Now().UTC(),Body:d.Body})
    if pubErr==nil { select { case confirmation:=<-confirms: if confirmation.Ack { _=d.Ack(false) } else { _=d.Nack(false,true) }; case <-ctx.Done(): _=d.Nack(false,true); case <-time.After(2*time.Second): _=d.Nack(false,true) } } else { _=d.Nack(false,true) }
    continue
   }
   a.invalidateJobCountCache(ctx)
   _=d.Ack(false)
  }
  _=ch.Close()
 }
}
func initTracing(ctx context.Context) (func(context.Context) error,error) {
 endpoint:=os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
 if endpoint=="" { return func(context.Context) error { return nil },nil }
 exporter,err:=otlptracehttp.New(ctx,otlptracehttp.WithEndpointURL(endpoint))
 if err!=nil { return nil,fmt.Errorf("create OTLP trace exporter: %w",err) }
 res,err:=resource.New(ctx,resource.WithAttributes(semconv.ServiceName("ergin-project-channel"),attribute.String("deployment.environment",env("APP_ENV","development"))))
 if err!=nil { return nil,fmt.Errorf("create trace resource: %w",err) }
 provider:=sdktrace.NewTracerProvider(sdktrace.WithBatcher(exporter),sdktrace.WithResource(res))
 otel.SetTracerProvider(provider)
 otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{},propagation.Baggage{}))
 return provider.Shutdown,nil
}

func main(){
 startupCtx,startupCancel:=context.WithTimeout(context.Background(),5*time.Second)
 shutdownTracing,traceErr:=initTracing(startupCtx)
 startupCancel()
 if traceErr!=nil { log.Fatalf("tracing startup failed: %v",traceErr) }
 cfg:=loadConfig(); app,err:=newApplication(cfg); if err!=nil { log.Fatalf("startup failed: %v",err) }; defer app.close()
 ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM); defer stop()
 defer func(){ shutdownCtx,cancel:=context.WithTimeout(context.Background(),5*time.Second); defer cancel(); if err:=shutdownTracing(shutdownCtx); err!=nil { log.Printf("tracing shutdown: %v",err) } }()
 go app.worker(ctx)
 go app.dispatchOutbox(ctx)
 srv:=&http.Server{Addr:cfg.addr,Handler:app.routes(),ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:15*time.Second,IdleTimeout:60*time.Second}
 go func(){ <-ctx.Done(); c,cancel:=context.WithTimeout(context.Background(),10*time.Second); defer cancel(); _=srv.Shutdown(c) }()
 log.Printf("API listening on %s",cfg.addr)
 if err=srv.ListenAndServe(); err!=nil && !errors.Is(err,http.ErrServerClosed){ log.Fatalf("http server: %v",err) }
}
