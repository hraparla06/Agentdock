FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.work* ./
COPY packages/protocol/proto/ packages/protocol/proto/
COPY services/gateway/ services/gateway/
RUN CGO_ENABLED=0 go build -trimpath -o /out/agentdock ./services/gateway

FROM build AS test-build
RUN CGO_ENABLED=0 go test -c -o /out/gateway.test ./services/gateway

FROM postgres:17.6-bookworm AS runtime
WORKDIR /app
COPY --from=build /out/agentdock /usr/local/bin/agentdock
COPY migrations/ /app/migrations/
USER postgres
ENTRYPOINT ["/usr/local/bin/agentdock"]

FROM runtime AS integration
COPY --from=test-build /out/gateway.test /usr/local/bin/gateway.test
ENTRYPOINT ["/usr/local/bin/gateway.test"]

FROM runtime AS gateway
