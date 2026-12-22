FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 HOME=/workspace
RUN apt-get update -qq && apt-get install -y --no-install-recommends git ca-certificates && rm -rf /var/lib/apt/lists/* && adduser --system --group --uid 10001 app && install -d -o app -g app -m 0750 /workspace /workspace/projects
WORKDIR /src
COPY . /src
RUN test -s src/SIMPLE_STEPS/frontend_dist/index.html && python -m pip install --no-cache-dir . && python -m pip check
WORKDIR /workspace
USER 10001:10001
EXPOSE 8000
CMD ["simple-steps","--workspace","/workspace","--host","0.0.0.0","--port","8000","--no-browser"]
