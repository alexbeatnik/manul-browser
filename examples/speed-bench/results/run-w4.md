
3 rounds, 4 worker(s), 26 tests, http://127.0.0.1:65439

| | Manul | Playwright | Manul / Playwright |
|---|---:|---:|---:|
| whole run, median | 15.4s | 16.6s | 0.9× |
| whole run, fastest | 15.2s | 16.6s | |
| whole run, slowest | 15.9s | 16.7s | |
| sum of test medians | 39.2s | 51.9s | 0.8× |

| test | Manul | Playwright | Manul / Playwright |
|---|---:|---:|---:|
| cross_page_journey | 0.89s | 1.15s | 0.8× |
| form_countries | 1.22s | 1.10s | 1.1× |
| form_free_plan | 0.63s | 0.90s | 0.7× |
| form_pro_plan | 0.62s | 0.98s | 0.6× |
| form_resubmit | 0.97s | 1.04s | 0.9× |
| form_terms_gate | 0.36s | 1.01s | 0.4× |
| home_navigation | 0.73s | 0.96s | 0.8× |
| keyboard_search | 0.78s | 0.85s | 0.9× |
| login_admin | 0.70s | 1.37s | 0.5× |
| login_member | 0.79s | 1.45s | 0.5× |
| login_switch_users | 1.16s | 1.22s | 1.0× |
| login_unknown_user | 1.04s | 1.56s | 0.7× |
| login_wrong_password | 0.80s | 1.40s | 0.6× |
| mouse_everything | 0.93s | 1.08s | 0.9× |
| mouse_hover_copy | 0.79s | 0.88s | 0.9× |
| mouse_menu_and_board | 1.07s | 1.12s | 1.0× |
| quotes_cycle | 4.84s | 7.13s | 0.7× |
| quotes_mocked | 3.95s | 5.76s | 0.7× |
| shop_add_each | 0.84s | 1.05s | 0.8× |
| shop_boots | 0.73s | 0.91s | 0.8× |
| shop_from_home | 0.67s | 1.29s | 0.5× |
| shop_help_links | 0.86s | 1.03s | 0.8× |
| shop_team_edit | 0.93s | 0.93s | 1.0× |
| shop_team_remove | 0.99s | 0.98s | 1.0× |
| slow_feed | 4.52s | 5.84s | 0.8× |
| slow_report | 7.38s | 8.88s | 0.8× |

Manul, by command (all rounds):

| command | count per run | mean | share of time |
|---|---:|---:|---:|
| VERIFY | 150 | 97 ms | 37% |
| CLICK | 130 | 84 ms | 28% |
| NAVIGATE | 26 | 197 ms | 13% |
| WAIT_FOR | 3 | 1384 ms | 11% |
| FILL | 44 | 20 ms | 2% |
| DRAG | 3 | 201 ms | 2% |
| PRESS | 9 | 65 ms | 2% |
| VERIFY_PAGE | 42 | 13 ms | 1% |
| VERIFY_FIELD | 46 | 11 ms | 1% |
| SELECT | 6 | 78 ms | 1% |
| HOVER | 4 | 30 ms | 0% |
| DOUBLE_CLICK | 3 | 39 ms | 0% |
| CHECK | 9 | 12 ms | 0% |
| RIGHT_CLICK | 2 | 32 ms | 0% |
| UNCHECK | 5 | 11 ms | 0% |
| MOCK | 1 | 46 ms | 0% |
| SET | 22 | 2 ms | 0% |
| TYPE | 1 | 11 ms | 0% |
