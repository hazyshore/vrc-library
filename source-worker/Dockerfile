FROM mcr.microsoft.com/playwright/python:v1.63.0-noble
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt && mkdir -p /data && chown pwuser:pwuser /data
COPY worker.py ./
USER pwuser
CMD ["python", "worker.py", "--host", "0.0.0.0", "--data", "/data"]
