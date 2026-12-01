define delete-files
	python3 -c "import shutil;shutil.rmtree('$(1)', ignore_errors=True)"
endef

codestyle: deps
	npm run lint

codestyle-fix: deps
	npm run lint:fix

unittests: deps
	npm test

clean:
	$(call delete-files,dist)

# npm ci writes node_modules/.package-lock.json, so it only needs to run again
# when package.json or the lockfile is newer than the last install.
deps: node_modules/.package-lock.json

node_modules/.package-lock.json: package.json package-lock.json
	npm ci

build:
	npm run build

dist: deps clean build

.PHONY: codestyle codestyle-fix unittests deps build dist clean
