# How many stores can one search ask?

Measured on 2027-01-01 on one desktop with 12 logical processors. The lists are copies of ten real ones (KaBuM, Havan, Savegnago and others), 920 MB for 500 stores. This is the time to look through the lists on disk, **without the network**, the best of three runs, so the files were already in the memory of the system.

| Stores | No page fits | "ssd nvme 1tb" | Heap in use |
| ------ | ------------ | -------------- | ----------- |
| 10     | 0.2 s        | 0.2 s          | 4 MB        |
| 50     | 0.6 s        | 0.7 s          | 3 MB        |
| 100    | 1.1 s        | 1.3 s          | 4 MB        |
| 500    | 5.5 s        | 6.5 s          | 11 MB       |

- **Up to 100 stores the lists need nothing new.** Stores are read at the same time, each at its own pace. Two searches over eight real stores took 8 and 16 seconds, because of the pages and not of the lists.
- **At 500 the lists alone take most of a search.** An index of their words would be needed then. PostgreSQL can hold it, so a search engine, a queue or a vector database is still not needed.
- The gateway accepts 30 stores that are read through their lists (`maxDiscoveryStores`). The limit is a choice, and can go up when there are that many stores to ask.
- What limits an answer today is not the machine. It is how many stores allow a program, and how many pages each gives in a few seconds: on eight real stores, 37 pages were read for "ssd nvme 1tb" and 68 more fitted.

Not measured: lists that are not in memory yet, 500 stores that answer at the same time, and the traffic of reading that many pages.
