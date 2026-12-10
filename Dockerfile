# ---- build stage ----
FROM golang:1.25-alpine AS build
WORKDIR /src

COPY go.mod go.sum ./
COPY third_party ./third_party
RUN go mod download

COPY . .
ARG COMMIT=dev
RUN CGO_ENABLED=0 go build -ldflags "-X main.commit=${COMMIT}" -o /out/chess-bot ./cmd/bot

# ---- run stage ----
FROM alpine:3.20
RUN apk add --no-cache tzdata ca-certificates
WORKDIR /app
COPY --from=build /out/chess-bot /app/chess-bot

ENV DB_PATH=/data/chess.db
VOLUME ["/data"]
EXPOSE 8080

ENTRYPOINT ["/app/chess-bot"]
