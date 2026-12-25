FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /flow . && CGO_ENABLED=0 go build -trimpath -o /demo ./cmd/demo

FROM alpine:3.25
RUN apk add --no-cache ca-certificates
COPY --from=build /flow /demo /
COPY compose-flows.json /flows.json
USER 65532:65532
ENTRYPOINT ["/flow"]
