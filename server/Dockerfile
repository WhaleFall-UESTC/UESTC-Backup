FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go schema.sql ./
RUN CGO_ENABLED=0 go build -trimpath -o /bkserver .

FROM scratch
COPY --from=build /bkserver /bkserver
USER 65532:65532
EXPOSE 8443
ENTRYPOINT ["/bkserver", "-addr", ":8443", "-data", "/data", "-cert", "/certs/server.crt", "-key", "/certs/server.key"]
