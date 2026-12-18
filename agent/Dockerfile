FROM node:22.19.0-alpine AS agent-build

WORKDIR /src/agent
COPY agent/package.json agent/package-lock.json ./
ARG NPM_REGISTRY=https://registry.npmjs.org
RUN --mount=type=cache,target=/root/.npm npm ci --ignore-scripts --no-audit --registry=$NPM_REGISTRY
COPY agent/tsconfig.json ./
COPY agent/src ./src
COPY agent/migrations ./migrations
COPY agent/harness ./harness
RUN npm run build && npm prune --omit=dev --ignore-scripts --offline --no-audit

FROM node:22.19.0-alpine

WORKDIR /app
ENV NODE_ENV=production

COPY agent/package.json agent/package-lock.json ./
COPY --from=agent-build /src/agent/node_modules ./node_modules
COPY --from=agent-build /src/agent/dist ./dist
COPY --from=agent-build /src/agent/harness ./harness
COPY docker/agent-healthcheck.mjs /usr/local/bin/agent-healthcheck.mjs
RUN mkdir -p /data && chown -R node:node /data

USER node
EXPOSE 18081
HEALTHCHECK --interval=10s --timeout=3s --start-period=15s --retries=10 \
    CMD ["node", "/usr/local/bin/agent-healthcheck.mjs"]
CMD ["node", "dist/src/server.js"]
