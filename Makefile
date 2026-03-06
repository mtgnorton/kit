.PHONY: tag
# make tag v=v0.1.4
tag:
	@if [ -z "$(v)" ]; then \
		echo "Error: Missing version parameter 'v'. Usage: make tag v=v0.1.3"; \
		exit 1; \
	fi
	git tag $(v) && git push origin $(v)