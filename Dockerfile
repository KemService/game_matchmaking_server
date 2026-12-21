# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations

ENV CGO_ENABLED=0 GOOS=linux

RUN for svc in frontend admin-api mmf director mock-game-server; do \
      go build -trimpath -ldflags="-s -w" -o /out/${svc} ./cmd/${svc}; \
    done

FROM gcr.io/distroless/static-debian12:nonroot AS frontend
COPY --from=build /out/frontend /app/frontend
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/app/frontend"]

FROM gcr.io/distroless/static-debian12:nonroot AS admin-api
COPY --from=build /out/admin-api /app/admin-api
COPY --from=build /src/migrations /app/migrations
USER nonroot:nonroot
EXPOSE 8082
ENTRYPOINT ["/app/admin-api"]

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

FROM gcr.io/distroless/static-debian12:nonroot AS mock-game-server
COPY --from=build /out/mock-game-server /app/mock-game-server
USER nonroot:nonroot
EXPOSE 9000 7777
ENTRYPOINT ["/app/mock-game-server"]
