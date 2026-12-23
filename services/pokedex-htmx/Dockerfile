FROM node:24-alpine AS build

WORKDIR /repo

# Build from the repository root so COPY includes ../pokedex/clients/ts.
COPY . .

WORKDIR /repo/services/pokedex-htmx

# The linked client's entry point lives in dist/.
RUN for c in ./clients/ts ../*/clients/ts; do \
      [ -f "$c/package.json" ] || continue; \
      ( cd "$c" && npm ci --no-audit --no-fund && npm run build ); \
    done

RUN npm ci

RUN npm run build

FROM gcr.io/distroless/nodejs24-debian12:nonroot

ARG VERSION=dev
ENV VERSION=$VERSION

WORKDIR /app
COPY --from=build --chown=65532:65532 /repo/services/pokedex-htmx/dist/server.js ./

USER 65532:65532
EXPOSE 3000
# The distroless nodejs image's entrypoint is already `node`.
CMD ["server.js"]
