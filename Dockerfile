# syntax=docker/dockerfile:1
# Base images are pinned by digest; Dependabot proposes updates.
FROM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w -X main.version=${VERSION}" -o /out/gateway ./cmd/gateway \
    && mkdir /out/state

FROM gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab
COPY --from=build /out/gateway /gateway
# A volume mounted here takes this owner: the gateway does not run as root.
COPY --from=build --chown=nonroot:nonroot /out/state /var/lib/opencommerce
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/gateway"]
