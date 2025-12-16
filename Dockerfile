FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/server ./cmd/server && CGO_ENABLED=0 go build -trimpath -o /out/seed ./cmd/seed
FROM alpine:3.23
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 financex
COPY --from=build /out/server /out/seed /usr/local/bin/
USER financex
EXPOSE 8080
ENTRYPOINT ["server"]
