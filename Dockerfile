# Stage 1: Build Vue 3 + Tailwind frontend into app/webui/dist
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /src/web/frontend
COPY web/frontend/package.json web/frontend/package-lock.json ./
RUN npm ci
COPY web/frontend/ ./
RUN npm run build

# Stage 2: Build statically-linked Go binary with embedded SPA
FROM --platform=$BUILDPLATFORM golang:1.27 AS builder

ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY=https://proxy.golang.org,direct

WORKDIR /app

COPY go.mod go.sum ./
ENV GOPROXY=${GOPROXY}
RUN go mod download

COPY . .
COPY --from=frontend /src/app/webui/dist ./app/webui/dist

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /app/chat2api ./cmd

# Stage 3: Minimal runtime image
FROM alpine:latest

ENV ENV=prod
ENV TZ=Asia/Shanghai

RUN apk add --no-cache ca-certificates tzdata \
    && addgroup -g 10001 -S chat2api \
    && adduser -u 10001 -S -G chat2api chat2api \
    && mkdir -p /app/conf /app/logs \
    && chown -R chat2api:chat2api /app

WORKDIR /app
COPY --from=builder --chown=chat2api:chat2api /app/chat2api /app/chat2api
COPY --chown=chat2api:chat2api version.txt /app/version.txt

USER chat2api

EXPOSE 3040
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD wget -qO- http://127.0.0.1:3040/health >/dev/null 2>&1 || exit 1
CMD [ "/app/chat2api" ]
