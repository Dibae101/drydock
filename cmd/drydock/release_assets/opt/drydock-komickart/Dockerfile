FROM python:3.12-slim
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 DJANGO_SETTINGS_MODULE=drydock_settings DEBUG=False EMAIL_HOST=localhost EMAIL_PORT=25 EMAIL_HOST_USER="" EMAIL_HOST_PASSWORD="" EMAIL_USE_TLS=False
WORKDIR /app
RUN python -m pip install --no-cache-dir 'Django>=5.2,<5.3' 'Pillow>=11,<13' 'requests>=2.32.4,<3' 'django-admin-thumbnails>=0.2.9,<1' 'python-decouple==3.8' 'gunicorn>=23,<24' 'whitenoise>=6.9,<7'
COPY . /app
RUN adduser --system --group --uid 10001 app && install -d -o app -g app -m 0750 /data /data/media && install -d -o app -g app -m 0755 /app-media && rm -rf /app/static/admin && SECRET_KEY=build-only-not-used-at-runtime python manage.py collectstatic --noinput
USER app
EXPOSE 8000
CMD ["gunicorn", "--bind", "0.0.0.0:8000", "--workers", "2", "greatcart.wsgi:application"]
