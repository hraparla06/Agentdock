FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.work ./
COPY services/gateway/ services/gateway/
RUN CGO_ENABLED=0 go build -trimpath -o /out/agentdock ./services/gateway

FROM postgres:17.6-bookworm
WORKDIR /app
COPY --from=build /out/agentdock /usr/local/bin/agentdock
COPY migrations/ /app/migrations/
USER postgres
ENTRYPOINT ["/usr/local/bin/agentdock"]
