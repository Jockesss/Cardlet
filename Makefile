.DEFAULT_GOAL := start

BIN  := bin/cardlet
PKG  := ./cmd/cardlet

# Параметры игры: make run N=30 MODE=mix LESSON=day
N      ?= 20
MODE   ?= ru-en
LESSON ?=
FILE   ?=
ADDR   ?= localhost:8080

ARGS := -n $(N) -mode $(MODE)
ifneq ($(LESSON),)
ARGS += -lesson "$(LESSON)"
endif
ifneq ($(FILE),)
ARGS += -file "$(FILE)"
endif

.PHONY: start web help run ru en mix all list build install test clean

start: ## Запустить веб-приложение и открыть браузер (команда по умолчанию)
	@go run $(PKG) -web -addr $(ADDR) $(if $(FILE),-file "$(FILE)")

web: start ## То же, что make start

help: ## Показать список команд
	@awk 'BEGIN {FS = ":.*## "} /^[a-z]+:.*## / {printf "  \033[1mmake %-8s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)
	@echo ""
	@echo "  Параметры: N=20 MODE=ru-en|en-ru|mix LESSON=<текст> FILE=<путь> ADDR=localhost:8080"
	@echo "  Пример:    make run N=30 MODE=mix LESSON=day"

run: ## Игра в терминале (с параметрами N, MODE, LESSON, FILE)
	@go run $(PKG) $(ARGS)

ru: ## RU → EN
	@$(MAKE) --no-print-directory run MODE=ru-en

en: ## EN → RU
	@$(MAKE) --no-print-directory run MODE=en-ru

mix: ## Направление вперемешку
	@$(MAKE) --no-print-directory run MODE=mix

all: ## Все слова подряд, вперемешку
	@$(MAKE) --no-print-directory run MODE=mix N=0

list: ## Уроки и количество слов
	@go run $(PKG) -list $(if $(FILE),-file "$(FILE)")

build: ## Собрать бинарник в bin/
	go build -o $(BIN) $(PKG)

install: ## Установить cardlet в GOPATH/bin
	go install $(PKG)

test: ## Запустить тесты
	go test ./...

clean: ## Удалить bin/
	rm -rf bin
