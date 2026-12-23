import http from 'k6/http';
import { check, sleep } from 'k6';
import { Rate } from 'k6/metrics';
export const errorRate = new Rate('http_errors');
export const options = {
 scenarios: { steady_load: { executor: 'ramping-vus', startVUs: 10, stages: [
  { duration: '30s', target: 100 }, { duration: '60s', target: 500 }, { duration: '30s', target: 0 }
 ], gracefulRampDown: '10s' } },
 thresholds: { http_req_failed: ['rate<0.01'], http_req_duration: ['p(95)<500'], http_errors: ['rate<0.01'] }
};
export default function () {
 const base = __ENV.BASE_URL || 'http://localhost:8080';
 const headers = {'Content-Type':'application/json','Idempotency-Key':'k6-'+__VU+'-'+__ITER};
 if (__ENV.API_TOKEN) headers.Authorization = 'Bearer '+__ENV.API_TOKEN;
 const response = http.post(base + '/v1/jobs', JSON.stringify({type:'load-test',payload:{source:'k6',value:42}}), {headers});
 const ok = check(response, {'job accepted': r => r.status === 202});
 errorRate.add(!ok);
 sleep(1);
}
