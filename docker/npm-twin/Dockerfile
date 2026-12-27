FROM alpine:3.23@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2
RUN adduser -D -u 10001 twin
COPY npm-twin /usr/local/bin/npm-twin
COPY base.jsonl /opt/npm-twin/base.jsonl
USER twin
# The clock is the command's own, a step clock that starts where the seed ends (docs/npm.md,
# "The example world"): on a wall clock its year of downloads is over and its CI's token has ended.
ENV NPM_TWIN_ADDR=0.0.0.0:8084 NPM_TWIN_DOWNLOADS_ADDR=0.0.0.0:8085 NPM_TWIN_SEED_FILE=/opt/npm-twin/base.jsonl
EXPOSE 8084 8085
HEALTHCHECK --interval=10s --timeout=3s --start-period=5s CMD wget -q -O /dev/null http://127.0.0.1:8084/_twin/status || exit 1
ENTRYPOINT ["/usr/local/bin/npm-twin"]
