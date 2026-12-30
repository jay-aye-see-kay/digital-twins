FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN adduser -D -u 10001 twin
COPY buildkite-twin /usr/local/bin/buildkite-twin
COPY base.jsonl /opt/buildkite-twin/base.jsonl
USER twin
ENV BUILDKITE_TWIN_ADDR=0.0.0.0:8081 BUILDKITE_TWIN_SEED_FILE=/opt/buildkite-twin/base.jsonl
EXPOSE 8081
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8081/__control/status || exit 1
ENTRYPOINT ["/usr/local/bin/buildkite-twin"]
