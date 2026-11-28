FROM golang:1.24.6-bookworm AS build
WORKDIR /src
COPY native/go.mod native/go.sum ./
RUN go mod download
COPY native/ ./
COPY VERSION /version
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(cat /version) -X main.deployment=docker" -o /vrc-library .

# Export the application separately when the installed image stays in place.
FROM scratch AS app-artifact
COPY --from=build /vrc-library /vrc-library
COPY CHANGELOG.md /CHANGELOG.md

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -o 10001 -g 10001 /data /library
COPY --from=build /vrc-library /usr/local/bin/vrc-library
COPY CHANGELOG.md /usr/local/bin/CHANGELOG.md
COPY LICENSE THIRD-PARTY-NOTICES.md /usr/local/share/doc/vrc-library/
COPY third_party/go/NOTICES.txt /usr/local/share/doc/vrc-library/third_party/go/NOTICES.txt
USER 10001:10001
VOLUME ["/data", "/library"]
EXPOSE 18891
HEALTHCHECK CMD ["/usr/local/bin/vrc-library", "-healthcheck", "-listen", "127.0.0.1:18891"]
ENTRYPOINT ["/usr/local/bin/vrc-library"]
CMD ["-listen", ":18891", "-data", "/data", "-roots", "/library"]
