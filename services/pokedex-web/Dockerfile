# Build with npm, then copy the output into a distroless Node image.
# Both base tags can pick up patches on rebuild.
FROM node:24-alpine AS build

WORKDIR /repo

# Build from the repository root so COPY includes ../pokedex/clients/ts.
COPY . .

WORKDIR /repo/services/pokedex-web

# Build the generated client first. Its package entry point is in dist/.
RUN for c in ./clients/ts ../*/clients/ts; do \
      [ -f "$c/package.json" ] || continue; \
      ( cd "$c" && npm ci --no-audit --no-fund && npm run build ); \
    done

# Vite and TypeScript are devDependencies.
RUN npm ci

# Vite bundles the server dependencies so the image needs no node_modules.
RUN npm run build

FROM gcr.io/distroless/nodejs24-debian12:nonroot

# The server includes VERSION in its logs.
ARG VERSION=dev
ENV VERSION=$VERSION

WORKDIR /app
COPY --from=build --chown=65532:65532 /repo/services/pokedex-web/dist/server.js ./

# Keep this COPY when updating the Dockerfile from a template.
# The server exits without assets/.vite/manifest.json, as it did in
# cd9a3d2. Keep the files in make run-dist in sync with this image.
COPY --from=build --chown=65532:65532 /repo/services/pokedex-web/dist/assets ./assets

USER 65532:65532
EXPOSE 3000
# The distroless nodejs image's entrypoint is already `node`.
CMD ["server.js"]
