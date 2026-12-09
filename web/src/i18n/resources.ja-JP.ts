import type { ResourceLanguage } from "i18next";

import { jaJP as account } from "./messages/areas/account/ja-JP";
import { jaJP as canvasA } from "./messages/areas/canvasA/ja-JP";
import { jaJP as canvasB } from "./messages/areas/canvasB/ja-JP";
import { jaJP as canvasC } from "./messages/areas/canvasC/ja-JP";
import { jaJP as canvasPage } from "./messages/areas/canvasPage/ja-JP";
import { jaJP as create } from "./messages/areas/create/ja-JP";
import { jaJP as drama } from "./messages/areas/drama/ja-JP";
import { jaJP as ecommerce } from "./messages/areas/ecommerce/ja-JP";
import { jaJP as home } from "./messages/areas/home/ja-JP";
import { jaJP as library } from "./messages/areas/library/ja-JP";
import { jaJP } from "./messages/ja-JP";

/** 日语：公共目录 + 全部区域命名空间。 */
export const resources: ResourceLanguage = {
    translation: {
        ...jaJP,
        home,
        create,
        library,
        account,
        canvasPage,
        canvasA,
        canvasB,
        canvasC,
        drama,
        ecommerce,
    },
};
