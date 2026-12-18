# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM node:24-bookworm-slim AS frontend
WORKDIR /src/frontend
COPY frontend/package*.json ./
RUN npm ci
COPY frontend/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.27.5-bookworm AS builder
ENV CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=frontend /src/frontend/dist ./frontend/dist
RUN test -s routes.json && test -s stops.json && test -s kazakhstan.osm.pbf
RUN mkdir -p /out && go run ./cmd/osm-preprocess -input kazakhstan.osm.pbf -output /out/almaty.walk.bin
RUN GOOS=windows GOARCH=amd64 go build -trimpath -tags "desktop,production" -ldflags "-s -w -H windowsgui" -o /out/almaty-transit-scope.exe .
RUN cp routes.json stops.json /out/

FROM scratch AS export
COPY --from=builder /out/ /
