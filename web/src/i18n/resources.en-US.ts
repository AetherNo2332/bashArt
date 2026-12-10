import type { ResourceLanguage } from "i18next";

import { enUS as account } from "./messages/areas/account/en-US";
import { enUS as canvasA } from "./messages/areas/canvasA/en-US";
import { enUS as canvasB } from "./messages/areas/canvasB/en-US";
import { enUS as canvasC } from "./messages/areas/canvasC/en-US";
import { enUS as canvasPage } from "./messages/areas/canvasPage/en-US";
import { enUS as create } from "./messages/areas/create/en-US";
import { enUS as drama } from "./messages/areas/drama/en-US";
import { enUS as ecommerce } from "./messages/areas/ecommerce/en-US";
import { enUS as home } from "./messages/areas/home/en-US";
import { enUS as library } from "./messages/areas/library/en-US";
import { enUS } from "./messages/en-US";

/** 英文：公共目录 + 全部区域命名空间。 */
export const resources: ResourceLanguage = {
    translation: {
        ...enUS,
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
