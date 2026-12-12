import type { ResourceLanguage } from "i18next";

import { zhCN as account } from "./messages/areas/account/zh-CN";
import { zhCN as canvasA } from "./messages/areas/canvasA/zh-CN";
import { zhCN as canvasB } from "./messages/areas/canvasB/zh-CN";
import { zhCN as canvasC } from "./messages/areas/canvasC/zh-CN";
import { zhCN as canvasPage } from "./messages/areas/canvasPage/zh-CN";
import { zhCN as create } from "./messages/areas/create/zh-CN";
import { zhCN as drama } from "./messages/areas/drama/zh-CN";
import { zhCN as ecommerce } from "./messages/areas/ecommerce/zh-CN";
import { zhCN as home } from "./messages/areas/home/zh-CN";
import { zhCN as library } from "./messages/areas/library/zh-CN";
import { zhCN } from "./messages/zh-CN";

/** 简体中文：公共目录 + 全部区域命名空间，形状与旧 buildResources() 一致。 */
export const resources: ResourceLanguage = {
    translation: {
        ...zhCN,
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
