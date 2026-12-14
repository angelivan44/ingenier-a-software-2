# Etapa 1: compila el servidor, el runner de migraciones y los procesos por lotes.
FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags "-s -w" -o /out/ ./cmd/api ./cmd/migrar ./cmd/lote

# Etapa 2: imagen final solo con los binarios, sin herramientas de compilación.
# Los scripts de Oracle van dentro de /migrar: no hace falta copiar archivos.
FROM alpine:3.22
RUN adduser -D app
USER app
COPY --from=build /out/api /server
COPY --from=build /out/migrar /migrar
COPY --from=build /out/lote /lote
EXPOSE 3000
ENTRYPOINT ["/server"]
