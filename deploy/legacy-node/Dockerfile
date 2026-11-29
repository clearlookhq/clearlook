# One image, four roles (PRD 6.1). Built from one commit.
FROM node:24-alpine AS build
WORKDIR /src
COPY package.json package-lock.json ./
COPY apps apps
COPY packages packages
RUN npm ci --ignore-scripts && npm run build

FROM node:24-alpine
WORKDIR /app
ENV NODE_ENV=production
COPY --from=build /src /app
WORKDIR /app/apps/app
EXPOSE 8000
CMD ["npx", "tsx", "src/server/main.ts"]
