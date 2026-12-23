# Build:  docker build -t blockerd .      Run: see docker-compose.yml
# Pro:    docker build --build-arg EDITION=pro -t blockerd .
FROM node:20-alpine AS web
ARG EDITION=
WORKDIR /src/web
COPY web/package.json ./
RUN npm cache clean --force
RUN npm install --legacy-peer-deps --install-strategy=shallow
COPY web/ ./
RUN VITE_EDITION="${EDITION}" npm run build

FROM golang:1.26-alpine AS build
ARG EDITION=
WORKDIR /src
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN ED="${EDITION}"; \
    if [ -z "$ED" ]; then [ -f pro/plugin.go ] && ED=pro || ED=community; fi; \
    TAGS=""; [ "$ED" = "pro" ] && TAGS="-tags pro"; \
    go mod tidy && CGO_ENABLED=0 go build $TAGS -trimpath -ldflags "-s -w" -o /blockerd ./cmd/blockerd

FROM alpine:3.20
COPY --from=build /blockerd /usr/local/bin/blockerd
ENV BLOCKER_MODE=server BLOCKER_DATA=/data BLOCKER_DNS=:53 BLOCKER_HTTP=0.0.0.0:8553 BLOCKER_PAGE_COUNT_CAP=10000
VOLUME /data
EXPOSE 53/udp 53/tcp 8553/tcp
ENTRYPOINT ["blockerd"]
