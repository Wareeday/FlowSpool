"""Run against an isolated default demo with Playwright and Chromium."""
import os
from playwright.sync_api import sync_playwright

with sync_playwright() as p:
    browser = p.chromium.launch(executable_path=os.getenv("CHROME"))
    page = browser.new_page()
    page.set_default_timeout(15000)
    page.goto("http://127.0.0.1:8080")
    page.fill("#token", os.environ["API_TOKEN"])
    page.click("#connect")
    page.wait_for_selector("text=Connected · admin")
    page.click("#create")
    page.fill("#name", "browser-test")
    page.locator("#palette button").nth(0).drag_to(page.locator("#steps"))
    page.get_by_text("Uppercase", exact=True).click()
    assert page.locator(".node").count() == 2
    page.click("#save")
    page.wait_for_selector("text=Saved browser-test")
    page.click("#run")
    page.wait_for_selector("#result:has-text('HELLO FROM FLOWSPOOL')")
    print(page.inner_text("#result"))
    browser.close()
