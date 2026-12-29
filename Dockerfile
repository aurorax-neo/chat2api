# Stage 1: Build Vue 3 + Tailwind frontend into app/webui/dist
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /src/web/frontend
COPY web/frontend/package.json web/frontend/package-lock.json ./
RUN npm ci
COPY web/frontend/ ./
RUN npm run build

# Stage 2: Build statically-linked Go binary with embedded SPA
FROM --platform=$BUILDPLATFORM golang:1.27.5 AS builder

ARG TARGETOS
ARG TARGETARCH

WORKDIR /app

COPY go.mod go.sum ./
ENV GOPROXY=https://goproxy.cn,direct
RUN go mod download

COPY . .
COPY --from=frontend /src/app/webui/dist ./app/webui/dist

RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -o /app/chat2api ./cmd

# Stage 3: Minimal runtime image
FROM alpine:latest

ENV ENV=prod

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
CMD [ "/app/chat2api" ]
