FROM golang:1.23-alpine AS test

WORKDIR /src
COPY go.mod ./
COPY cmd ./cmd
COPY internal ./internal
RUN go test ./...

FROM test AS build
RUN CGO_ENABLED=0 go build -trimpath -o /out/truespeed-helper ./cmd/truespeed-helper

FROM scratch AS runtime
COPY --from=build /out/truespeed-helper /truespeed-helper
USER 65532:65532
EXPOSE 8787
ENTRYPOINT ["/truespeed-helper"]
