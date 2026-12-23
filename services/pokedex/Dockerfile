# Build bin/app for the target Linux architecture before building the image.
# CI uses CGO_ENABLED=0 so the binary can run without libc in distroless.
# UID 65532 matches the Deployment's runAsUser.
FROM gcr.io/distroless/static-debian12:nonroot

COPY --chown=65532:65532 bin/app /app/app

USER 65532:65532
EXPOSE 3000
ENTRYPOINT ["/app/app"]
