FROM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS build
RUN adduser -D -u 10001 blacktrail \
    && mkdir -p /src /out/data/uploads \
    && chown -R blacktrail:blacktrail /src /out
USER blacktrail
ENV CGO_ENABLED=0 GOPATH=/home/blacktrail/go GOCACHE=/home/blacktrail/.cache
WORKDIR /src
COPY --chown=blacktrail:blacktrail go.mod go.sum ./
RUN go mod download && go mod verify
COPY --chown=blacktrail:blacktrail cmd cmd
COPY --chown=blacktrail:blacktrail internal internal
COPY --chown=blacktrail:blacktrail migrations migrations
RUN go build -trimpath -ldflags="-s -w" -o /out/blacktrail ./cmd/blacktrail \
    && printf 'root:x:0:0:root:/root:/sbin/nologin\nblacktrail:x:10001:10001::/nonexistent:/sbin/nologin\n' > /out/passwd \
    && printf 'root:x:0:\nblacktrail:x:10001:\n' > /out/group

# Runtime: the binary and nothing else, no shell and no package manager.
FROM gcr.io/distroless/static-debian12@sha256:d75cdd72874d4790092fcb1b058493ecf6bb5bf2b2b897045b00ff01d91843f2
COPY --from=build /out/passwd /etc/passwd
COPY --from=build /out/group /etc/group
COPY --from=build /out/blacktrail /blacktrail
COPY --from=build --chown=10001:10001 /out/data /data
USER blacktrail
EXPOSE 8000
HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=3 CMD ["/blacktrail", "healthcheck"]
ENTRYPOINT ["/blacktrail"]
CMD ["serve"]
