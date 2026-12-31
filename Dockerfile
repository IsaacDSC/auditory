FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/node ./cmd/node
RUN CGO_ENABLED=0 go build -o /out/data-plane ./cmd/data-plane
RUN CGO_ENABLED=0 go build -o /out/control-plane ./cmd/control-plane
RUN CGO_ENABLED=0 go build -o /out/echo ./cmd/echo

FROM alpine:3.20
COPY --from=build /out/node /node
COPY --from=build /out/data-plane /data-plane
COPY --from=build /out/control-plane /control-plane
COPY --from=build /out/echo /echo
