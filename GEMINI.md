# GEMINI.md - Swerve Project Context

## Project Overview
Swerve is a high-performance URL redirection service built with Go (1.24) and designed to work alongside Traefik as an edge router. It allows managing thousands of redirect rules across multiple domains using simple CSV files as configuration.

### Key Technologies
- **Language:** Go 1.24
- **Orchestration:** Docker & Docker Compose
- **Edge Router:** Traefik v3.0
- **Configuration:** CSV files (Local or S3)
- **Hot Reloading:** Air (for local development)

### Architecture
- **Traefik:** Handles SSL termination (Let's Encrypt), HTTP/HTTPS traffic routing, and domain-based load balancing.
- **Swerve App:** A lightweight Go server that:
    - Loads redirect rules into memory from CSV files.
    - Matches incoming requests against these rules based on Host, Path (Exact or Regex), and Weight.
    - Performs the HTTP redirect (301, 302, etc.).
    - Supports dynamic URL rewriting using $path and regex capture groups ($1, $2, etc.).
    - Provides a health check endpoint.

## Building and Running

### Local Development
1.  **Prepare Override:**
    ```bash
    cp docker-compose.override.yml.dist docker-compose.override.yml
    ```
2.  **Start with Hot Reload:**
    ```bash
    docker-compose up --build
    ```
    The `air` tool watches for changes in `.go`, `.toml`, and `.csv` files and automatically reloads the application.

### Production
1.  **Configuration:** Update `docker-compose.yml` with your email for ACME/SSL and the target Host domains.
2.  **Run:**
    ```bash
    docker-compose up -d
    ```

### Testing
Automated tests are located in `swerve/main_test.go` and cover rule parsing, redirection logic (including weighting and query strings), and health checks.

To run the tests:
```bash
cd swerve
go test -v .
```

## Development Conventions

### Redirect Rule Format (CSV)
Rules are stored in `redirects/*.csv`. Each file must follow this schema:
`source_host,match_type,source_path_or_regex,target_url_format,status_code,weight`

- **source_host:** The domain (e.g., `old-site.com`).
- **match_type:** `exact` or `regex`.
- **source_path_or_regex:** Path or Go regex pattern.
- **target_url_format:** Destination URL. Supports $path and capture groups like $1.
- **status_code:** HTTP status (e.g., `301`, `302`).
- **weight:** Integer; higher weight rules are evaluated first.

### Environment Variables
| Variable | Description | Default |
| --- | --- | --- |
| `SWERVE_CSV_SRC` | Path to CSV files or S3 URI (`s3://...`) | `/app/redirects` |
| `SWERVE_POLL_INTERVAL` | Interval to poll for rule changes (e.g., `5m`) | `0` (disabled) |
| `SWERVE_HEALTH_CHECK_PATH` | Path for health check (e.g., `/healthz`) | (none) |
| `AWS_REGION` | AWS region for S3 rules | (none) |

### Code Style
- Uses `github.com/jessevdk/go-flags` for option parsing.
- Uses `sync.RWMutex` to safely reload rules without downtime.
- Logs redirect events in structured JSON format.

## Key Files
- `swerve/main.go`: The core application logic.
- `swerve/main_test.go`: Unit and integration tests.
- `docker-compose.yml`: Production orchestration and Traefik configuration.
- `redirects/`: Directory for CSV rule files.
- `swerve/Dockerfile` & `swerve/Dockerfile-dev`: Container definitions.
- `swerve/.air.toml`: Hot-reloading configuration.
