# Kubernetes

[← Scaling and multi-host deployment](../scaling.md)

Sample manifests to start from. PostgreSQL and Redis are assumed to run outside the cluster (managed services or their own operator). Redis must accept non-TLS connections and not run in Cluster mode.

## Build images

No images are published. Build and push them to your registry:

```bash
for svc in frontend admin mmf director; do
  docker build --target "$svc" -t "registry.example.com/mm/$svc:1.0.0" .
  docker push "registry.example.com/mm/$svc:1.0.0"
done
```

## Required setting

Set `enableServiceLinks: false` on every application Pod. By default Kubernetes creates environment variables from Service names (a Service named `frontend` yields `FRONTEND_PORT=tcp://...`), which can collide with application settings.

## Namespace, ConfigMap and Secret

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: matchmaking
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: mm-config
  namespace: matchmaking
data:
  LOG_LEVEL: "info"
  DEFAULT_REGION: "ap-southeast"
  REDIS_ADDR: "redis.internal.example.com:6379"
  REDIS_USERNAME: "default"
  REDIS_DB: "0"
  OM_CORE_ADDR: "om-core:50581"
  MMF_ADDR: "mmf:50502"
  TICKET_STATE_TTL_SEC: "900"
  ACCEPT_TIMEOUT_MS: "3000"
  HEALTHCHECK_TIMEOUT_MS: "1500"
  REGISTRATION_ALLOWED_CONTROL_CIDRS: ""
  TRUST_PROXY_HEADERS: "true"
---
apiVersion: v1
kind: Secret
metadata:
  name: mm-secret
  namespace: matchmaking
type: Opaque
stringData:
  REDIS_PASSWORD: "<redis_password>"
  DATABASE_URL: "postgres://mm_user:<postgres_password>@postgres.internal.example.com:5432/matchmaking?sslmode=require"
  ADMIN_INIT_PASSWORD: "<admin_password>"
```

Never commit real Secrets to Git. Add other [environment variables](../configuration/environment.md) to the ConfigMap when you need non-default values.

## frontend

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: frontend
  namespace: matchmaking
spec:
  replicas: 3
  selector:
    matchLabels: { app: frontend }
  strategy:
    rollingUpdate: { maxSurge: 1, maxUnavailable: 0 }
  template:
    metadata:
      labels: { app: frontend }
    spec:
      enableServiceLinks: false
      terminationGracePeriodSeconds: 30
      securityContext: { runAsNonRoot: true, runAsUser: 65532 }
      containers:
        - name: frontend
          image: registry.example.com/mm/frontend:1.0.0-beta
          envFrom:
            - configMapRef: { name: mm-config }
            - secretRef: { name: mm-secret }
          ports:
            - containerPort: 8080
          readinessProbe:
            httpGet: { path: /readyz, port: 8080 }
          livenessProbe:
            httpGet: { path: /healthz, port: 8080 }
          resources:
            requests: { cpu: 250m, memory: 256Mi }
---
apiVersion: v1
kind: Service
metadata:
  name: frontend
  namespace: matchmaking
spec:
  selector: { app: frontend }
  ports:
    - port: 8080
---
apiVersion: policy/v1
kind: PodDisruptionBudget
metadata:
  name: frontend
  namespace: matchmaking
spec:
  minAvailable: 2
  selector:
    matchLabels: { app: frontend }
```

The `resources` values are a starting point; adjust them from load tests. CPU-based HPA does not reflect connection count, and scaling down drops the searches of players on the removed Pod, so make `scaleDown` slow.

## director, mmf, om-core

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: director
  namespace: matchmaking
spec:
  replicas: 2   # one active, one standby
  selector:
    matchLabels: { app: director }
  template:
    metadata:
      labels: { app: director }
    spec:
      enableServiceLinks: false
      terminationGracePeriodSeconds: 30
      securityContext: { runAsNonRoot: true, runAsUser: 65532 }
      containers:
        - name: director
          image: registry.example.com/mm/director:1.0.0-beta
          envFrom:
            - configMapRef: { name: mm-config }
            - secretRef: { name: mm-secret }
          readinessProbe:
            httpGet: { path: /readyz, port: 9103 }
          livenessProbe:
            httpGet: { path: /healthz, port: 9103 }
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: mmf
  namespace: matchmaking
spec:
  replicas: 1
  selector:
    matchLabels: { app: mmf }
  template:
    metadata:
      labels: { app: mmf }
    spec:
      enableServiceLinks: false
      securityContext: { runAsNonRoot: true, runAsUser: 65532 }
      containers:
        - name: mmf
          image: registry.example.com/mm/mmf:1.0.0-beta
          envFrom:
            - configMapRef: { name: mm-config }
            - secretRef: { name: mm-secret }
          ports:
            - containerPort: 50502
          readinessProbe:
            httpGet: { path: /readyz, port: 9102 }
          livenessProbe:
            httpGet: { path: /healthz, port: 9102 }
---
apiVersion: v1
kind: Service
metadata:
  name: mmf
  namespace: matchmaking
spec:
  selector: { app: mmf }
  ports:
    - port: 50502
---
apiVersion: apps/v1
kind: Deployment
metadata:
  name: om-core
  namespace: matchmaking
spec:
  replicas: 1
  strategy:
    type: Recreate   # avoid two om-core instances during an update
  selector:
    matchLabels: { app: om-core }
  template:
    metadata:
      labels: { app: om-core }
    spec:
      enableServiceLinks: false
      containers:
        - name: om-core
          # Pin by digest in production
          image: us-docker.pkg.dev/open-match-public-images/open-match2/om-core@sha256:57003077dae638801826138332f5793364fe13995de78b4475c8951e17e37e54
          env:
            - { name: OM_GRPC_PORT, value: "50581" }
            - { name: OM_REDIS_WRITE_HOST, value: redis.internal.example.com }
            - { name: OM_REDIS_WRITE_PORT, value: "6379" }
            - { name: OM_REDIS_WRITE_USER, value: default }
            - name: OM_REDIS_WRITE_PASSWORD
              valueFrom: { secretKeyRef: { name: mm-secret, key: REDIS_PASSWORD } }
            - { name: OM_REDIS_READ_HOST, value: redis.internal.example.com }
            - { name: OM_REDIS_READ_PORT, value: "6379" }
            - { name: OM_REDIS_READ_USER, value: default }
            - name: OM_REDIS_READ_PASSWORD
              valueFrom: { secretKeyRef: { name: mm-secret, key: REDIS_PASSWORD } }
            - { name: OM_OTEL_SIDECAR, value: "false" }
            - { name: OM_CACHE_TICKET_TTL_MS, value: "3600000" }
          ports:
            - containerPort: 50581
          readinessProbe:
            tcpSocket: { port: 50581 }
---
apiVersion: v1
kind: Service
metadata:
  name: om-core
  namespace: matchmaking
spec:
  selector: { app: om-core }
  ports:
    - port: 50581
```

A single `om-core` is a single point of failure: matchmaking pauses while the Pod restarts. See [why replicating it is not yet recommended](architecture.md#mmf-and-om-core).

## admin

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: admin
  namespace: matchmaking
spec:
  replicas: 1
  selector:
    matchLabels: { app: admin }
  template:
    metadata:
      labels: { app: admin }
    spec:
      enableServiceLinks: false
      securityContext: { runAsNonRoot: true, runAsUser: 65532 }
      containers:
        - name: admin
          image: registry.example.com/mm/admin:1.0.0-beta
          envFrom:
            - configMapRef: { name: mm-config }
            - secretRef: { name: mm-secret }
          env:
            - { name: ADMIN_COOKIE_SECURE, value: "true" }
            - { name: ADMIN_API_ADVERTISED_URL, value: "https://mm-admin.internal.example.com" }
          ports:
            - containerPort: 8082
          readinessProbe:
            httpGet: { path: /readyz, port: 8082 }
          livenessProbe:
            httpGet: { path: /healthz, port: 8082 }
---
apiVersion: v1
kind: Service
metadata:
  name: admin
  namespace: matchmaking
spec:
  selector: { app: admin }
  ports:
    - port: 8082
```

Reach the Admin page through a VPN, an internal Ingress or `kubectl port-forward -n matchmaking svc/admin 8081:8082`. With `port-forward` over HTTP, set `ADMIN_COOKIE_SECURE` to `false`.

## Ingress for the WebSocket

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: frontend
  namespace: matchmaking
  # Add your ingress controller's WebSocket timeout annotations
spec:
  ingressClassName: your-ingress-class
  tls:
    - hosts: [match.example.com]
      secretName: match-tls
  rules:
    - host: match.example.com
      http:
        paths:
          - path: /ws/matchmaking
            pathType: Prefix
            backend:
              service:
                name: frontend
                port: { number: 8080 }
```

Check two things in your ingress controller's documentation:

- The idle connection timeout must be longer than 15 seconds (the `frontend` ping interval).
- The controller must **overwrite** `X-Forwarded-For` with the client IP rather than append to the client's value, because `TRUST_PROXY_HEADERS=true` uses the first entry. If that cannot be guaranteed, set it to `false`, disable the application IP limit (`RATE_LIMIT_IP_PER_MIN=0`) and limit at the ingress.

## NetworkPolicy

`om-core` and `mmf` have no authentication, so allow only the services that need them. Requires a CNI with NetworkPolicy support.

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: om-core
  namespace: matchmaking
spec:
  podSelector:
    matchLabels: { app: om-core }
  ingress:
    - from:
        - podSelector:
            matchExpressions:
              - { key: app, operator: In, values: [frontend, director] }
      ports:
        - port: 50581
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: mmf
  namespace: matchmaking
spec:
  podSelector:
    matchLabels: { app: mmf }
  ingress:
    - from:
        - podSelector:
            matchLabels: { app: om-core }
      ports:
        - port: 50502
```

## Deployment order

1. Namespace, ConfigMap, Secret.
2. `admin`; wait until Ready so migrations finish.
3. `om-core`, `mmf`.
4. `director`, `frontend`.
5. Ingress.
