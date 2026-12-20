# ВышМаркет

Gateway принимает HTTP-запросы и передаёт их в Orders или Payments. У каждого сервиса своя база PostgreSQL. Оплата запускается через RabbitMQ после создания заказа. [Схема](docs/HW4/architecture.svg) · [Отчёт](docs/HW4/Отчет_чистовик.pdf) · [OpenAPI](openapi.yaml)

## Запуск

Для запуска нужен Docker с Compose. Для локальной сборки и тестов нужен Go 1.24 или новее. Запустите проект из его корня.

```sh
docker compose up --build -d --wait
docker compose ps
```

API доступен на `http://127.0.0.1:8080`. Порт можно задать переменной `VYSHMARKET_PORT` при запуске. Чтобы остановить проект с сохранением данных, выполните `docker compose down`.

## Примеры запросов

Передавайте идентификатор пользователя в `X-User-Id`. Суммы и баланс указаны в целых копейках. В примере пользователь кладёт 2 500 копеек на счёт и оформляет заказ на 1 000 копеек.

```sh
url="http://127.0.0.1:${VYSHMARKET_PORT:-8080}"
user="demo-$(date +%s)"

curl -sS -X POST "$url/accounts" -H "X-User-Id: $user"
curl -sS "$url/accounts/top-up" -H "X-User-Id: $user" \
  -H 'Content-Type: application/json' -d '{"amount":2500}'
curl -sS "$url/accounts/balance" -H "X-User-Id: $user"

order=$(curl -fsS "$url/orders" -H "X-User-Id: $user" \
  -H 'Content-Type: application/json' -d '{"amount":1000,"description":"Учебник"}')
printf '%s\n' "$order"
id=$(printf '%s\n' "$order" | python3 -c 'import json, sys; print(json.load(sys.stdin)["id"])')

curl -sS "$url/orders" -H "X-User-Id: $user"
curl -sS "$url/orders/$id" -H "X-User-Id: $user"
```

Каждый успешный повтор `POST /orders` создаёт новый заказ. Проверяйте статус уже созданного заказа через `GET /orders/{id}`.

В Postman откройте **Import**, выберите `openapi.yaml` и импортируйте его как **Postman Collection**. В запросах коллекции укажите адрес своего Gateway и значение `X-User-Id`. [Руководство Postman](https://learning.postman.com/docs/getting-started/importing-and-exporting/importing-data/#import-api-definitions-and-specifications)

| Статус API | Статус из примера ТЗ | Значение |
| --- | --- | --- |
| `PENDING` | `NEW` | Заказ создан, оплата ещё обрабатывается |
| `PAID` | `FINISHED` | Деньги списаны |
| `PAYMENT_FAILED` | `CANCELLED` | Счёта нет или на нём недостаточно денег |

## Как проходит оплата

1. Orders записывает заказ и событие в outbox одной транзакцией и возвращает `PENDING`. Фоновый обработчик отправляет событие в `payment.requests`.
2. Payments записывает `order_id` в inbox, проводит списание при наличии средств и записывает результат в свой outbox одной транзакцией. Ключ `order_id` допускает только одну обработку заказа. Payments подтверждает доставку после коммита.
3. Payments публикует результат в `payment.results`. Orders обновляет статус, только пока он `PENDING`, поэтому повторная доставка сохраняет уже установленный результат.

Очереди и сообщения RabbitMQ сохраняются на диске. Издатель помечает запись outbox отправленной после подтверждения RabbitMQ, если брокер не вернул сообщение как недоставленное. При сбое запись остаётся в PostgreSQL, а отправка повторяется после восстановления соединения, в том числе после перезапуска сервиса. Если издатель завершится между подтверждением и записью отметки, сообщение может прийти повторно.

Пополнение и списание выполняются атомарными SQL-запросами к одной строке счёта. PostgreSQL блокирует строку на время обновления и проверяет условие достаточного баланса перед списанием. Параллельные операции не теряют изменения и не уводят баланс в минус.

## Тесты

```sh
go test -count=1 ./...
VYSHMARKET_URL="http://127.0.0.1:${VYSHMARKET_PORT:-8080}" go test -count=1 ./...
VYSHMARKET_URL="http://127.0.0.1:${VYSHMARKET_PORT:-8080}" VYSHMARKET_FAILURE_TESTS=1 go test -count=1 ./...
```

Первая команда запускает проверки без запущенных сервисов. Вторая включает HTTP-интеграцию с запущенным Compose-проектом. Третья включает все сценарии, в том числе остановку и повторный запуск контейнеров проекта. Сценарии остановки создают и меняют только собственные тестовые данные проекта. Запускайте их из корня проекта, указав адрес его Gateway.
