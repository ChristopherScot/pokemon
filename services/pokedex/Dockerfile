# Build bin/app for the target Linux architecture with CGO_ENABLED=0. The
# distroless image has no libc.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --chown=65532:65532 bin/app /app/app

USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/app"]
