
5 rounds, 1 worker(s), 26 tests, http://127.0.0.1:64823

| | Manul | Playwright | Manul / Playwright |
|---|---:|---:|---:|
| whole run, median | 38.8s | 41.1s | 0.9× |
| whole run, fastest | 37.4s | 40.7s | |
| whole run, slowest | 39.2s | 41.9s | |
| sum of test medians | 33.0s | 38.9s | 0.8× |

| test | Manul | Playwright | Manul / Playwright |
|---|---:|---:|---:|
| cross_page_journey | 0.71s | 1.07s | 0.7× |
| form_countries | 1.02s | 0.56s | 1.8× |
| form_free_plan | 0.40s | 0.40s | 1.0× |
| form_pro_plan | 0.49s | 0.42s | 1.2× |
| form_resubmit | 0.58s | 0.49s | 1.2× |
| form_terms_gate | 0.33s | 0.41s | 0.8× |
| home_navigation | 0.43s | 0.90s | 0.5× |
| keyboard_search | 0.60s | 0.36s | 1.7× |
| login_admin | 0.41s | 0.58s | 0.7× |
| login_member | 0.68s | 0.52s | 1.3× |
| login_switch_users | 0.63s | 0.50s | 1.3× |
| login_unknown_user | 0.56s | 0.53s | 1.1× |
| login_wrong_password | 0.53s | 0.49s | 1.1× |
| mouse_everything | 0.82s | 0.62s | 1.3× |
| mouse_hover_copy | 0.34s | 0.43s | 0.8× |
| mouse_menu_and_board | 0.82s | 0.64s | 1.3× |
| quotes_cycle | 4.67s | 7.00s | 0.7× |
| quotes_mocked | 3.95s | 5.73s | 0.7× |
| shop_add_each | 0.63s | 0.47s | 1.3× |
| shop_boots | 0.59s | 0.46s | 1.3× |
| shop_from_home | 0.44s | 0.57s | 0.8× |
| shop_help_links | 0.58s | 0.47s | 1.2× |
| shop_team_edit | 0.60s | 0.44s | 1.3× |
| shop_team_remove | 0.67s | 0.48s | 1.4× |
| slow_feed | 4.47s | 5.68s | 0.8× |
| slow_report | 7.06s | 8.69s | 0.8× |

Manul, by command (all rounds):

| command | count per run | mean | share of time |
|---|---:|---:|---:|
| VERIFY | 150 | 94 ms | 42% |
| CLICK | 130 | 74 ms | 29% |
| WAIT_FOR | 3 | 1395 ms | 13% |
| NAVIGATE | 26 | 103 ms | 8% |
| DRAG | 3 | 207 ms | 2% |
| PRESS | 9 | 64 ms | 2% |
| FILL | 44 | 9 ms | 1% |
| SELECT | 6 | 67 ms | 1% |
| VERIFY_FIELD | 46 | 6 ms | 1% |
| VERIFY_PAGE | 42 | 5 ms | 1% |
| DOUBLE_CLICK | 3 | 21 ms | 0% |
| HOVER | 4 | 16 ms | 0% |
| CHECK | 9 | 6 ms | 0% |
| UNCHECK | 5 | 8 ms | 0% |
| RIGHT_CLICK | 2 | 20 ms | 0% |
| SET | 22 | 1 ms | 0% |
| TYPE | 1 | 4 ms | 0% |
| MOCK | 1 | 4 ms | 0% |
