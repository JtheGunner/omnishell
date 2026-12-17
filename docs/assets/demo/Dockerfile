# check=skip=InvalidDefaultArgInFrom
# Image for record.sh: omnishell built from the checkout plus the pinned
# recording and rendering tools. The build context is the repository root.
ARG GO_VERSION
FROM golang:${GO_VERSION}-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY modules ./modules
RUN CGO_ENABLED=0 go build -buildvcs=false -o /omnishell ./cmd/omnishell

FROM alpine:3.23.8
# `=~` pins the upstream version and accepts Alpine's own package rebuilds,
# which replace the previous build in the repository.
RUN apk add --no-cache \
    'asciinema=~2.4.0' \
    'bash=~5.3' \
    'expect=~5.45' \
    'nodejs=~24' \
    'npm=~11'
# --before also freezes svg-term-cli's transitive dependencies, which it
# declares as ranges.
RUN npm install --global --before=2026-12-01 svg-term-cli@2.1.1
COPY --from=build /omnishell /usr/local/bin/omnishell
COPY docs/assets/demo/bashrc /root/.bashrc
COPY docs/assets/demo/session.sh docs/assets/demo/driver.exp /demo/
ENV HOME=/root SHELL=/bin/bash TERM=xterm-256color LANG=C.UTF-8
WORKDIR /root
CMD ["sh", "/demo/session.sh"]
