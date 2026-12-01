FROM golang:1.25-alpine as builder

# install build dependencies
RUN apk add --no-cache --update git gcc musl-dev

ARG LNTOP_SRC_PATH

WORKDIR $GOPATH/src/github.com/hieblmi/lntop
COPY "$LNTOP_SRC_PATH" .

ENV CGO_ENABLED=0
ENV GO111MODULE=on
RUN go install ./...

# ---------------------------------------------------------------------------------------------------------------------------

FROM golang:1.25-alpine as final

RUN apk add --no-cache \
    bash fish gettext-envsubst \
    ca-certificates \
    tini

ENTRYPOINT ["/sbin/tini", "--"]

ENV PATH $PATH:/root

ARG LNTOP_CONF_PATH=.

# copy the binaries and entrypoint from the builder image.
COPY --from=builder /go/bin/lntop /bin/

WORKDIR /root

COPY "$LNTOP_CONF_PATH/home" ./
