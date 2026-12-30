FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
# Alpine splits git-http-backend out of git.
RUN apk add --no-cache git git-daemon && adduser -D -u 10001 twin
COPY github-twin /usr/local/bin/github-twin
COPY base.jsonl /opt/github-twin/base.jsonl
USER twin
ENV GITHUB_TWIN_ADDR=0.0.0.0:8080 GITHUB_TWIN_SEED_FILE=/opt/github-twin/base.jsonl
# The API, and the container and npm registries, which are served only with
# --container-addr and --npm-addr (docs/releasing.md#container-images).
EXPOSE 8080 8082 8083
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8080/__control/status || exit 1
ENTRYPOINT ["/usr/local/bin/github-twin"]
