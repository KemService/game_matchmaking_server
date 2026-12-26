# Kubernetes

[← Mở rộng và triển khai nhiều máy](../scaling.md)

Manifest mẫu để bắt đầu. PostgreSQL và Redis giả định chạy ngoài cụm (dịch vụ quản lý hoặc operator riêng). Redis phải cho kết nối không TLS và không ở chế độ Cluster.

## Build image

Repo chưa phát hành image. Build và đẩy lên registry của bạn:

```bash
for svc in frontend admin mmf director; do
  docker build --target "$svc" -t "registry.example.com/mm/$svc:1.0.0" .
  docker push "registry.example.com/mm/$svc:1.0.0"
done
```

## Lưu ý bắt buộc

Đặt `enableServiceLinks: false` trên mọi Pod của ứng dụng. Mặc định Kubernetes tạo biến môi trường từ tên Service; Service tên `frontend` sinh ra `FRONTEND_PORT=tcp://...`, trong khi ứng dụng đọc `FRONTEND_PORT` như một số nguyên và dừng khi khởi động.

## Namespace, ConfigMap và Secret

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
  REDIS_PASSWORD: "change_me"
  DATABASE_URL: "postgres://mm_user:change_me@postgres.internal.example.com:5432/matchmaking?sslmode=require"
  ADMIN_INIT_PASSWORD: "change_me_admin"
```

Không commit Secret thật vào Git. Các biến khác trong [Biến môi trường](../configuration/environment.md) thêm vào ConfigMap khi cần khác giá trị mặc định.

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
          image: registry.example.com/mm/frontend:1.0.0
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

Giá trị `resources` là điểm bắt đầu, chỉnh theo kết quả kiểm thử tải. HPA theo CPU không phản ánh số kết nối; khi giảm số Pod, người chơi trên Pod bị xóa mất lượt tìm trận, nên đặt `scaleDown` chậm.

## director, mmf, om-core

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: director
  namespace: matchmaking
spec:
  replicas: 2   # một hoạt động, một dự phòng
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
          image: registry.example.com/mm/director:1.0.0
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
          image: registry.example.com/mm/mmf:1.0.0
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
    type: Recreate   # tránh hai om-core chạy song song khi cập nhật
  selector:
    matchLabels: { app: om-core }
  template:
    metadata:
      labels: { app: om-core }
    spec:
      enableServiceLinks: false
      containers:
        - name: om-core
          # Ghim theo digest khi chạy production
          image: us-docker.pkg.dev/open-match-public-images/open-match2/om-core:latest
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

Một `om-core` là điểm chết đơn: khi Pod khởi động lại, tìm trận tạm gián đoạn. Xem [lý do chưa khuyến nghị nhân bản](architecture.md#mmf-và-om-core).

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
          image: registry.example.com/mm/admin:1.0.0
          envFrom:
            - configMapRef: { name: mm-config }
            - secretRef: { name: mm-secret }
          env:
            - { name: ADMIN_COOKIE_SECURE, value: "true" }
            - { name: GAME_SERVER_API_BASE_URL, value: "https://mm-admin.internal.example.com" }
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

Truy cập trang Admin qua VPN, Ingress nội bộ hoặc `kubectl port-forward -n matchmaking svc/admin 8081:8082`. Khi dùng `port-forward` qua HTTP, đặt `ADMIN_COOKIE_SECURE` thành `false`.

## Ingress cho WebSocket

```yaml
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: frontend
  namespace: matchmaking
  # Thêm annotation timeout WebSocket theo ingress controller của bạn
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

Kiểm tra hai điều theo tài liệu của ingress controller đang dùng:

- Timeout cho kết nối im lặng phải dài hơn 20 giây (chu kỳ ping của `frontend`).
- Controller phải **ghi đè** `X-Forwarded-For` bằng IP client, không nối thêm vào giá trị client gửi lên, vì `TRUST_PROXY_HEADERS=true` lấy phần tử đầu tiên. Nếu không bảo đảm được, đặt `false` và tắt giới hạn theo IP ở ứng dụng (`RATE_LIMIT_IP_PER_MIN=0`), giới hạn ở tầng ingress.

## NetworkPolicy

`om-core` và `mmf` không có xác thực, nên chỉ cho dịch vụ cần thiết gọi vào. Cần CNI hỗ trợ NetworkPolicy.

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

## Thứ tự triển khai

1. Namespace, ConfigMap, Secret.
2. `admin`, đợi Ready để migration chạy xong.
3. `om-core`, `mmf`.
4. `director`, `frontend`.
5. Ingress.
