# syntax=docker/dockerfile:1

FROM node:24-alpine AS admin-ui
WORKDIR /src
COPY internal/admin/web/package.json internal/admin/web/package-lock.json ./
RUN npm ci
COPY internal/admin/web/ ./
RUN npm run build

FROM golang:1.26-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations

ENV CGO_ENABLED=0 GOOS=linux

RUN for svc in frontend admin mmf director; do \
      go build -trimpath -ldflags="-s -w" -o /out/${svc} ./cmd/${svc}; \
    done

FROM gcr.io/distroless/static-debian12:nonroot AS frontend
COPY --from=build /out/frontend /app/frontend
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/frontend"]

FROM gcr.io/distroless/static-debian12:nonroot AS admin
COPY --from=build /out/admin /app/admin
COPY --from=build /src/migrations /app/migrations
COPY --from=admin-ui /src/dist /app/admin-ui
ENV ADMIN_WEB_DIR=/app/admin-ui
USER nonroot:nonroot
EXPOSE 8082
ENTRYPOINT ["/app/admin"]

FROM gcr.io/distroless/static-debian12:nonroot AS mmf
COPY --from=build /out/mmf /app/mmf
USER nonroot:nonroot
EXPOSE 50502 9102
ENTRYPOINT ["/app/mmf"]

FROM gcr.io/distroless/static-debian12:nonroot AS director
COPY --from=build /out/director /app/director
USER nonroot:nonroot
EXPOSE 9103
ENTRYPOINT ["/app/director"]
