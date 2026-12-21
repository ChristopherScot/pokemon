# Two stages so the shipped image has no npm, no shell and no build
# tools. distroless/nodejs24-debian12:nonroot already runs as uid 65532.
#
# Neither stage is pinned by digest: a floating tag lands base changes
# on the next build. Pin both to a digest if that matters more than
# picking up patch releases.
FROM node:24-alpine AS build

WORKDIR /repo

# The REPOSITORY root is the build context, not this service's
# directory - that is what lets a service depend on a generated client
# in a sibling directory (`file:../<api>/clients/ts`).
COPY . .

WORKDIR /repo/services/pokedex-web

# A generated client ships TypeScript sources and compiles to dist/, so
# it is built before this service installs it: npm resolves the `file:`
# main into dist/ and finds nothing otherwise.
#
# Both layouts: clients/ts beside the service in a single-service repo,
# and a sibling service's in a monorepo. Neither glob matching is a
# service that consumes no client.
RUN for c in ./clients/ts ../*/clients/ts; do \
      [ -f "$c/package.json" ] || continue; \
      ( cd "$c" && npm ci --no-audit --no-fund && npm run build ); \
    done

# Dev deps included: the bundler and TypeScript are devDependencies and
# neither ends up in the image.
RUN npm ci

# One file out. Vite inlines every dependency (ssr.noExternal), so the
# runtime stage needs no node_modules and the sibling client's symlink
# never has to survive into the container.
RUN npm run build

FROM gcr.io/distroless/nodejs24-debian12:nonroot

# Stamped so every log line says which build produced it.
ARG VERSION=dev
ENV VERSION=$VERSION

WORKDIR /app
COPY --from=build --chown=65532:65532 /repo/services/pokedex-web/dist/server.js ./

# The browser assets are a SECOND build (vite.client.config.ts, outDir
# dist/assets, manifest: true) and need their own COPY. The server reads
# that manifest at startup to map entry names to hashed filenames, and
# exits immediately if it is absent:
#   Error: no asset manifest - run `npm run build:client` before starting
#
# This line is the one thing a regen from the node-service template will
# silently drop, because the template describes a plain node bundle with
# a single output. Dropping it was how cd9a3d2 shipped an image that
# crashlooped 1805 times while the previous ReplicaSet kept serving - the
# site stayed up, so nothing paged. It was dropped a second time by a
# hand-applied template block, which is what this comment is for.
#
# `make run-dist` copies the same files: change the two together.
COPY --from=build --chown=65532:65532 /repo/services/pokedex-web/dist/assets ./assets

USER 65532:65532
EXPOSE 3000
# The distroless nodejs image's entrypoint is already `node`.
CMD ["server.js"]
